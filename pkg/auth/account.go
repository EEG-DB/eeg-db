package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/eegdb/eegdb/pkg/audit"
	"golang.org/x/crypto/argon2"
)

// UserRecord is a human account. PasswordHash is deliberately never exposed.
type UserRecord struct {
	ID           int64                `json:"id"`
	Username     string               `json:"username"`
	IsAdmin      bool                 `json:"is_admin"`
	Permissions  []DatabasePermission `json:"permissions,omitempty"`
	CreatedAt    time.Time            `json:"created_at"`
	DisabledAt   *time.Time           `json:"disabled_at,omitempty"`
	Role         Role                 `json:"-"`
	TokenVersion int                  `json:"-"`
}

// DatabasePermission grants one global user read or write access to a database.
type DatabasePermission struct {
	DatabaseID string `json:"database_id"`
	Permission Role   `json:"permission"`
}

var (
	ErrUserNotFound               = errors.New("user not found")
	ErrDatabasePermissionNotFound = errors.New("database permission not found")
	dummyPasswordHash             = encodedPasswordHash("invalid-password-placeholder", make([]byte, 16))
)

// UserRepository persists global user accounts and the signing key for
// short-lived access tokens.
type UserRepository interface {
	LookupUser(ctx context.Context, username string) (UserRecord, string, error)
	CreateUser(ctx context.Context, username, passwordHash string, isAdmin bool, createdAt time.Time) (int64, error)
	CreateInitialAdmin(ctx context.Context, username, passwordHash string, createdAt time.Time) (int64, bool, error)
	ListUsers(ctx context.Context) ([]UserRecord, error)
	DisableUser(ctx context.Context, id int64, disabledAt time.Time) (disabled bool, lastAdmin bool, err error)
	EnableUser(ctx context.Context, id int64) (bool, error)
	UpdatePassword(ctx context.Context, id int64, passwordHash string) (bool, error)
	SetDatabasePermission(ctx context.Context, userID int64, databaseID string, permission Role, updatedAt time.Time) error
	RevokeDatabasePermission(ctx context.Context, userID int64, databaseID string) (bool, error)
	DatabasePermission(ctx context.Context, userID int64, databaseID string) (Role, error)
	DeleteDatabasePermissions(ctx context.Context, databaseID string) error
	SessionSigningKey(ctx context.Context) ([]byte, error)
	RotateSessionSigningKey(ctx context.Context) error
}

// AccessClaims are signed into a global access token.
type AccessClaims struct {
	Version      int    `json:"v"`
	Subject      string `json:"sub"`
	TokenVersion int    `json:"tv"`
	ExpiresAt    int64  `json:"exp"`
}

// AccountService authenticates passwords and signs/verifies short-lived
// access tokens. Passwords never leave this service except at login time over
// TLS; they are stored using Argon2id.
type AccountService struct {
	users   UserRepository
	enabled bool
	ttl     time.Duration
	audit   *audit.Logger
}

const maxAccessTokenSize = 4096

func NewAccountService(users UserRepository, enabled bool, ttl time.Duration) *AccountService {
	if ttl <= 0 {
		ttl = 8 * time.Hour
	}
	return &AccountService{users: users, enabled: enabled, ttl: ttl}
}

func (s *AccountService) Enabled() bool { return s != nil && s.enabled }

func (s *AccountService) SetAuditLogger(logger *audit.Logger) { s.audit = logger }

func (s *AccountService) auditEvent(action audit.Action, detail map[string]interface{}) {
	if s != nil && s.audit != nil {
		s.audit.Log(audit.Event{Action: action, Detail: detail})
	}
}

func (s *AccountService) CreateUser(ctx context.Context, username, password string, isAdmin bool) (UserRecord, error) {
	if s == nil || s.users == nil {
		return UserRecord{}, fmt.Errorf("account service is not configured")
	}
	username = strings.TrimSpace(username)
	if err := validateUsername(username); err != nil {
		return UserRecord{}, err
	}
	if err := validatePassword(password); err != nil {
		return UserRecord{}, err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return UserRecord{}, err
	}
	createdAt := time.Now().UTC()
	id, err := s.users.CreateUser(ctx, username, hash, isAdmin, createdAt)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return UserRecord{}, fmt.Errorf("username %q already exists", username)
		}
		return UserRecord{}, err
	}
	s.auditEvent(audit.ActionCreateUser, map[string]interface{}{"user_id": id, "username": username, "is_admin": isAdmin})
	return UserRecord{ID: id, Username: username, IsAdmin: isAdmin, CreatedAt: createdAt}, nil
}

// BootstrapAdmin creates the initial global administrator account exactly once.
// It is intended for local installation bootstrap; subsequent accounts must be
// created through an authenticated administrator API.
func (s *AccountService) BootstrapAdmin(ctx context.Context, username, password string) (UserRecord, error) {
	if s == nil || s.users == nil {
		return UserRecord{}, fmt.Errorf("account service is not configured")
	}
	username = strings.TrimSpace(username)
	if err := validateUsername(username); err != nil {
		return UserRecord{}, err
	}
	if err := validatePassword(password); err != nil {
		return UserRecord{}, err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return UserRecord{}, err
	}
	createdAt := time.Now().UTC()
	id, created, err := s.users.CreateInitialAdmin(ctx, username, hash, createdAt)
	if err != nil {
		return UserRecord{}, err
	}
	if !created {
		return UserRecord{}, fmt.Errorf("administrator account is already initialized")
	}
	s.auditEvent(audit.ActionCreateUser, map[string]interface{}{"user_id": id, "username": username, "is_admin": true, "bootstrap": true})
	return UserRecord{ID: id, Username: username, IsAdmin: true, CreatedAt: createdAt}, nil
}

func (s *AccountService) Login(ctx context.Context, username, password string) (string, AccessClaims, error) {
	if !s.Enabled() {
		return "", AccessClaims{}, fmt.Errorf("authentication is disabled")
	}
	username = strings.TrimSpace(username)
	rec, encoded, lookupErr := s.users.LookupUser(ctx, username)
	if lookupErr != nil {
		encoded = dummyPasswordHash
	}
	passwordValid := verifyPassword(encoded, password)
	if lookupErr != nil || rec.DisabledAt != nil || !passwordValid {
		s.auditEvent(audit.ActionLoginFailure, map[string]interface{}{"username": username})
		return "", AccessClaims{}, fmt.Errorf("invalid username or password")
	}
	claims := AccessClaims{Version: 3, Subject: rec.Username, TokenVersion: rec.TokenVersion, ExpiresAt: time.Now().UTC().Add(s.ttl).Unix()}
	token, err := s.sign(ctx, claims)
	if err != nil {
		return "", AccessClaims{}, err
	}
	s.auditEvent(audit.ActionLoginSuccess, map[string]interface{}{"user_id": rec.ID, "username": rec.Username})
	return token, claims, nil
}

func (s *AccountService) ValidateAccessToken(ctx context.Context, token string) (UserRecord, error) {
	if !s.Enabled() {
		return UserRecord{Username: "anonymous", Role: RoleAdmin}, nil
	}
	claims, err := s.verify(ctx, token)
	if err != nil || claims.ExpiresAt <= time.Now().UTC().Unix() {
		return UserRecord{}, fmt.Errorf("invalid or expired access token")
	}
	rec, _, err := s.users.LookupUser(ctx, claims.Subject)
	if err != nil || rec.DisabledAt != nil || rec.TokenVersion != claims.TokenVersion {
		return UserRecord{}, fmt.Errorf("invalid or expired access token")
	}
	if rec.IsAdmin {
		rec.Role = RoleAdmin
	}
	return rec, nil
}

// ValidateAccessTokenForDatabase resolves the user's current permission for a
// database. The token carries identity only; grants are never cached in it.
func (s *AccountService) ValidateAccessTokenForDatabase(ctx context.Context, token, databaseID string) (UserRecord, error) {
	rec, err := s.ValidateAccessToken(ctx, token)
	if err != nil || rec.IsAdmin {
		return rec, err
	}
	permission, err := s.users.DatabasePermission(ctx, rec.ID, strings.TrimSpace(databaseID))
	if errors.Is(err, ErrDatabasePermissionNotFound) {
		return rec, nil
	}
	if err != nil {
		return UserRecord{}, err
	}
	rec.Role = permission
	return rec, nil
}

// DatabaseAuthorizer returns a validator bound to one target database.
func (s *AccountService) DatabaseAuthorizer(databaseID string) HTTPAuthenticator {
	return databaseAuthorizer{accounts: s, databaseID: strings.TrimSpace(databaseID)}
}

type databaseAuthorizer struct {
	accounts   *AccountService
	databaseID string
}

func (a databaseAuthorizer) Enabled() bool { return a.accounts.Enabled() }

func (a databaseAuthorizer) ValidateAccessToken(ctx context.Context, token string) (UserRecord, error) {
	return a.accounts.ValidateAccessTokenForDatabase(ctx, token, a.databaseID)
}

func (s *AccountService) ListUsers(ctx context.Context) ([]UserRecord, error) {
	return s.users.ListUsers(ctx)
}

func (s *AccountService) SetDatabasePermission(ctx context.Context, userID int64, databaseID string, permission Role) error {
	databaseID = strings.TrimSpace(databaseID)
	if databaseID == "" {
		return fmt.Errorf("database is required")
	}
	if permission != RoleRead && permission != RoleWrite {
		return fmt.Errorf("database permission must be read or write")
	}
	if err := s.users.SetDatabasePermission(ctx, userID, databaseID, permission, time.Now().UTC()); err != nil {
		return err
	}
	s.auditEvent(audit.ActionGrantPermission, map[string]interface{}{"user_id": userID, "database_id": databaseID, "permission": permission})
	return nil
}

func (s *AccountService) RevokeDatabasePermission(ctx context.Context, userID int64, databaseID string) error {
	databaseID = strings.TrimSpace(databaseID)
	if databaseID == "" {
		return fmt.Errorf("database is required")
	}
	ok, err := s.users.RevokeDatabasePermission(ctx, userID, databaseID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("database permission not found")
	}
	s.auditEvent(audit.ActionRevokePermission, map[string]interface{}{"user_id": userID, "database_id": databaseID})
	return nil
}

func (s *AccountService) DeleteDatabasePermissions(ctx context.Context, databaseID string) error {
	return s.users.DeleteDatabasePermissions(ctx, strings.TrimSpace(databaseID))
}

func (s *AccountService) DisableUser(ctx context.Context, id int64) error {
	ok, lastAdmin, err := s.users.DisableUser(ctx, id, time.Now().UTC())
	if err != nil {
		return err
	}
	if lastAdmin {
		return fmt.Errorf("cannot disable the last administrator")
	}
	if !ok {
		return fmt.Errorf("user %d not found or already disabled", id)
	}
	s.auditEvent(audit.ActionDisableUser, map[string]interface{}{"user_id": id})
	return nil
}

func (s *AccountService) EnableUser(ctx context.Context, id int64) error {
	ok, err := s.users.EnableUser(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("user %d not found or already enabled", id)
	}
	s.auditEvent(audit.ActionEnableUser, map[string]interface{}{"user_id": id})
	return nil
}

func (s *AccountService) ResetPassword(ctx context.Context, id int64, password string) error {
	if err := validatePassword(password); err != nil {
		return err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	ok, err := s.users.UpdatePassword(ctx, id, hash)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("user %d not found", id)
	}
	s.auditEvent(audit.ActionResetPassword, map[string]interface{}{"user_id": id})
	return nil
}

func (s *AccountService) ChangePassword(ctx context.Context, username, currentPassword, newPassword string) error {
	rec, encoded, err := s.users.LookupUser(ctx, strings.TrimSpace(username))
	if err != nil || rec.DisabledAt != nil || !verifyPassword(encoded, currentPassword) {
		return fmt.Errorf("current password is invalid")
	}
	return s.ResetPassword(ctx, rec.ID, newPassword)
}

func (s *AccountService) RotateSessionSigningKey(ctx context.Context) error {
	if err := s.users.RotateSessionSigningKey(ctx); err != nil {
		return err
	}
	s.auditEvent(audit.ActionRotateSigningKey, nil)
	return nil
}

func (s *AccountService) ActiveAdminCount(ctx context.Context) (int, error) {
	users, err := s.ListUsers(ctx)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, user := range users {
		if user.DisabledAt == nil && user.IsAdmin {
			count++
		}
	}
	return count, nil
}

func (s *AccountService) sign(ctx context.Context, claims AccessClaims) (string, error) {
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	key, err := s.users.SessionSigningKey(ctx)
	if err != nil {
		return "", err
	}
	h := hmac.New(sha256.New, key)
	_, _ = h.Write([]byte(encoded))
	return encoded + "." + base64.RawURLEncoding.EncodeToString(h.Sum(nil)), nil
}

func (s *AccountService) verify(ctx context.Context, token string) (AccessClaims, error) {
	if len(token) == 0 || len(token) > maxAccessTokenSize {
		return AccessClaims{}, errors.New("malformed access token")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return AccessClaims{}, errors.New("malformed access token")
	}
	key, err := s.users.SessionSigningKey(ctx)
	if err != nil {
		return AccessClaims{}, err
	}
	given, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return AccessClaims{}, err
	}
	h := hmac.New(sha256.New, key)
	_, _ = h.Write([]byte(parts[0]))
	if !hmac.Equal(given, h.Sum(nil)) {
		return AccessClaims{}, errors.New("invalid access token signature")
	}
	var claims AccessClaims
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || json.Unmarshal(payload, &claims) != nil || claims.Version != 3 || claims.Subject == "" || claims.TokenVersion < 1 {
		return AccessClaims{}, errors.New("invalid access token claims")
	}
	return claims, nil
}

func validateUsername(username string) error {
	if len(username) < 3 || len(username) > 64 {
		return fmt.Errorf("username must be 3-64 characters")
	}
	for _, c := range username {
		if !(c == '-' || c == '_' || c == '.' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return fmt.Errorf("username contains invalid characters")
		}
	}
	return nil
}

func validatePassword(password string) error {
	if len(password) < 12 || len(password) > 1024 {
		return fmt.Errorf("password must be 12-1024 characters")
	}
	return nil
}

func hashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	return encodedPasswordHash(password, salt), nil
}

func encodedPasswordHash(password string, salt []byte) string {
	hash := argon2.IDKey([]byte(password), salt, 3, 64*1024, 2, 32)
	return fmt.Sprintf("argon2id$v=19$m=65536,t=3,p=2$%s$%s", base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(hash))
}

func verifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 5 || parts[0] != "argon2id" || parts[1] != "v=19" || parts[2] != "m=65536,t=3,p=2" {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(expected) != 32 {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, 3, 64*1024, 2, 32)
	return hmac.Equal(actual, expected)
}
