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
	SessionID    string               `json:"-"`
}

// DatabasePermission grants one global user read or write access to a database.
type DatabasePermission struct {
	DatabaseID string `json:"database_id"`
	Permission Role   `json:"permission"`
}

// SessionRecord describes one independently revocable login session.
type SessionRecord struct {
	ID        string     `json:"id"`
	UserID    int64      `json:"user_id"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

var (
	ErrUserNotFound               = errors.New("user not found")
	ErrDatabasePermissionNotFound = errors.New("database permission not found")
	ErrSessionNotFound            = errors.New("session not found")
	ErrLastAdministrator          = errors.New("cannot remove the last administrator")
	ErrAlreadyExists              = errors.New("already exists")
	ErrInvalidInput               = errors.New("invalid account input")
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
	SetAdmin(ctx context.Context, id int64, isAdmin bool) (updated bool, lastAdmin bool, err error)
	SetDatabasePermission(ctx context.Context, userID int64, databaseID string, permission Role, updatedAt time.Time) error
	RevokeDatabasePermission(ctx context.Context, userID int64, databaseID string) (bool, error)
	DatabasePermission(ctx context.Context, userID int64, databaseID string) (Role, error)
	DeleteDatabasePermissions(ctx context.Context, databaseID string) error
	SessionSigningKey(ctx context.Context) ([]byte, error)
	RotateSessionSigningKey(ctx context.Context) error
	CreateSession(ctx context.Context, session SessionRecord) error
	SessionActive(ctx context.Context, sessionID string, userID int64, now time.Time) (bool, error)
	ListSessions(ctx context.Context, userID int64) ([]SessionRecord, error)
	RevokeSession(ctx context.Context, sessionID string, revokedAt time.Time) (bool, error)
}

// AccessClaims are signed into a global access token.
type AccessClaims struct {
	Version      int    `json:"v"`
	Subject      string `json:"sub"`
	TokenVersion int    `json:"tv"`
	SessionID    string `json:"sid"`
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

func (s *AccountService) AuditSecurityEvent(ctx context.Context, action audit.Action, detail map[string]interface{}) {
	s.auditEvent(ctx, action, detail)
}

func (s *AccountService) auditEvent(ctx context.Context, action audit.Action, detail map[string]interface{}) {
	if s != nil && s.audit != nil {
		if detail == nil {
			detail = make(map[string]interface{})
		}
		if principal, ok := PrincipalFromContext(ctx); ok {
			detail["actor_user_id"] = principal.UserID
			detail["actor_username"] = principal.Username
			detail["actor_role"] = principal.Role
		}
		if metadata, ok := auditMetadataFromContext(ctx); ok {
			detail["remote_addr"] = metadata.RemoteAddr
			detail["request_id"] = metadata.RequestID
		}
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
			return UserRecord{}, fmt.Errorf("%w: username %q", ErrAlreadyExists, username)
		}
		return UserRecord{}, err
	}
	s.auditEvent(ctx, audit.ActionCreateUser, map[string]interface{}{"user_id": id, "username": username, "is_admin": isAdmin})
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
	s.auditEvent(ctx, audit.ActionCreateUser, map[string]interface{}{"user_id": id, "username": username, "is_admin": true, "bootstrap": true})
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
		s.auditEvent(ctx, audit.ActionLoginFailure, map[string]interface{}{"username": username})
		return "", AccessClaims{}, fmt.Errorf("invalid username or password")
	}
	now := time.Now().UTC()
	sessionID, err := randomSessionID()
	if err != nil {
		return "", AccessClaims{}, err
	}
	claims := AccessClaims{Version: 4, Subject: rec.Username, TokenVersion: rec.TokenVersion, SessionID: sessionID, ExpiresAt: now.Add(s.ttl).Unix()}
	if err := s.users.CreateSession(ctx, SessionRecord{ID: sessionID, UserID: rec.ID, CreatedAt: now, ExpiresAt: time.Unix(claims.ExpiresAt, 0).UTC()}); err != nil {
		return "", AccessClaims{}, err
	}
	token, err := s.sign(ctx, claims)
	if err != nil {
		_, _ = s.users.RevokeSession(ctx, sessionID, now)
		return "", AccessClaims{}, err
	}
	s.auditEvent(ctx, audit.ActionLoginSuccess, map[string]interface{}{"user_id": rec.ID, "username": rec.Username, "session_id": sessionID})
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
	active, err := s.users.SessionActive(ctx, claims.SessionID, rec.ID, time.Now().UTC())
	if err != nil || !active {
		return UserRecord{}, fmt.Errorf("invalid or expired access token")
	}
	rec.SessionID = claims.SessionID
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
		return fmt.Errorf("%w: database is required", ErrInvalidInput)
	}
	if permission != RoleRead && permission != RoleWrite {
		return fmt.Errorf("%w: database permission must be read or write", ErrInvalidInput)
	}
	if err := s.users.SetDatabasePermission(ctx, userID, databaseID, permission, time.Now().UTC()); err != nil {
		return err
	}
	s.auditEvent(ctx, audit.ActionGrantPermission, map[string]interface{}{"user_id": userID, "database_id": databaseID, "permission": permission})
	return nil
}

func (s *AccountService) RevokeDatabasePermission(ctx context.Context, userID int64, databaseID string) error {
	databaseID = strings.TrimSpace(databaseID)
	if databaseID == "" {
		return fmt.Errorf("%w: database is required", ErrInvalidInput)
	}
	ok, err := s.users.RevokeDatabasePermission(ctx, userID, databaseID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrDatabasePermissionNotFound
	}
	s.auditEvent(ctx, audit.ActionRevokePermission, map[string]interface{}{"user_id": userID, "database_id": databaseID})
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
		return ErrLastAdministrator
	}
	if !ok {
		return fmt.Errorf("%w: user %d not found or already disabled", ErrUserNotFound, id)
	}
	s.auditEvent(ctx, audit.ActionDisableUser, map[string]interface{}{"user_id": id})
	return nil
}

func (s *AccountService) EnableUser(ctx context.Context, id int64) error {
	ok, err := s.users.EnableUser(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: user %d not found or already enabled", ErrUserNotFound, id)
	}
	s.auditEvent(ctx, audit.ActionEnableUser, map[string]interface{}{"user_id": id})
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
		return fmt.Errorf("%w: user %d", ErrUserNotFound, id)
	}
	s.auditEvent(ctx, audit.ActionResetPassword, map[string]interface{}{"user_id": id})
	return nil
}

func (s *AccountService) SetAdmin(ctx context.Context, id int64, isAdmin bool) error {
	updated, lastAdmin, err := s.users.SetAdmin(ctx, id, isAdmin)
	if err != nil {
		return err
	}
	if lastAdmin {
		return ErrLastAdministrator
	}
	if !updated {
		return fmt.Errorf("%w: requested role is already assigned", ErrAlreadyExists)
	}
	s.auditEvent(ctx, audit.ActionChangeRole, map[string]interface{}{"user_id": id, "is_admin": isAdmin})
	return nil
}

func (s *AccountService) ListSessions(ctx context.Context, userID int64) ([]SessionRecord, error) {
	return s.users.ListSessions(ctx, userID)
}

func (s *AccountService) RevokeSession(ctx context.Context, sessionID string) error {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return fmt.Errorf("%w: session id is required", ErrInvalidInput)
	}
	ok, err := s.users.RevokeSession(ctx, sessionID, time.Now().UTC())
	if err != nil {
		return err
	}
	if !ok {
		return ErrSessionNotFound
	}
	s.auditEvent(ctx, audit.ActionRevokeSession, map[string]interface{}{"session_id": sessionID})
	return nil
}

func (s *AccountService) ChangePassword(ctx context.Context, username, currentPassword, newPassword string) error {
	rec, encoded, err := s.users.LookupUser(ctx, strings.TrimSpace(username))
	if err != nil || rec.DisabledAt != nil || !verifyPassword(encoded, currentPassword) {
		return fmt.Errorf("%w: current password is invalid", ErrInvalidInput)
	}
	return s.ResetPassword(ctx, rec.ID, newPassword)
}

func (s *AccountService) RotateSessionSigningKey(ctx context.Context) error {
	if err := s.users.RotateSessionSigningKey(ctx); err != nil {
		return err
	}
	s.auditEvent(ctx, audit.ActionRotateSigningKey, nil)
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
	if err != nil || json.Unmarshal(payload, &claims) != nil || claims.Version != 4 || claims.Subject == "" || claims.TokenVersion < 1 || claims.SessionID == "" {
		return AccessClaims{}, errors.New("invalid access token claims")
	}
	return claims, nil
}

func randomSessionID() (string, error) {
	data := make([]byte, 24)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func validateUsername(username string) error {
	if len(username) < 3 || len(username) > 64 {
		return fmt.Errorf("%w: username must be 3-64 characters", ErrInvalidInput)
	}
	for _, c := range username {
		if !(c == '-' || c == '_' || c == '.' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return fmt.Errorf("%w: username contains invalid characters", ErrInvalidInput)
		}
	}
	return nil
}

func validatePassword(password string) error {
	if len(password) < 12 || len(password) > 1024 {
		return fmt.Errorf("%w: password must be 12-1024 characters", ErrInvalidInput)
	}
	if strings.TrimSpace(password) == "" {
		return fmt.Errorf("%w: password must not be blank", ErrInvalidInput)
	}
	allSame := true
	for i := 1; i < len(password); i++ {
		if password[i] != password[0] {
			allSame = false
			break
		}
	}
	if allSame {
		return fmt.Errorf("%w: password must not contain one repeated character", ErrInvalidInput)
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
