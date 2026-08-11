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

	"golang.org/x/crypto/argon2"
)

// UserRecord is a human account. PasswordHash is deliberately never exposed.
type UserRecord struct {
	ID          int64                `json:"id"`
	Username    string               `json:"username"`
	IsAdmin     bool                 `json:"is_admin"`
	Permissions []DatabasePermission `json:"permissions,omitempty"`
	CreatedAt   time.Time            `json:"created_at"`
	DisabledAt  *time.Time           `json:"disabled_at,omitempty"`
	Role        Role                 `json:"-"`
}

// DatabasePermission grants one global user read or write access to a database.
type DatabasePermission struct {
	DatabaseID string `json:"database_id"`
	Permission Role   `json:"permission"`
}

var (
	ErrUserNotFound               = errors.New("user not found")
	ErrDatabasePermissionNotFound = errors.New("database permission not found")
)

// UserRepository persists global user accounts and the signing key for
// short-lived access tokens.
type UserRepository interface {
	LookupUser(ctx context.Context, username string) (UserRecord, string, error)
	CreateUser(ctx context.Context, username, passwordHash string, isAdmin bool, createdAt time.Time) (int64, error)
	CreateInitialAdmin(ctx context.Context, username, passwordHash string, createdAt time.Time) (int64, bool, error)
	ListUsers(ctx context.Context) ([]UserRecord, error)
	DisableUser(ctx context.Context, id int64, disabledAt time.Time) (disabled bool, lastAdmin bool, err error)
	SetDatabasePermission(ctx context.Context, userID int64, databaseID string, permission Role, updatedAt time.Time) error
	RevokeDatabasePermission(ctx context.Context, userID int64, databaseID string) (bool, error)
	DatabasePermission(ctx context.Context, userID int64, databaseID string) (Role, error)
	DeleteDatabasePermissions(ctx context.Context, databaseID string) error
	SessionSigningKey(ctx context.Context) ([]byte, error)
}

// AccessClaims are signed into a global access token.
type AccessClaims struct {
	Version   int    `json:"v"`
	Subject   string `json:"sub"`
	ExpiresAt int64  `json:"exp"`
}

// AccountService authenticates passwords and signs/verifies short-lived
// access tokens. Passwords never leave this service except at login time over
// TLS; they are stored using Argon2id.
type AccountService struct {
	users   UserRepository
	enabled bool
	ttl     time.Duration
}

const maxAccessTokenSize = 4096

func NewAccountService(users UserRepository, enabled bool, ttl time.Duration) *AccountService {
	if ttl <= 0 {
		ttl = 8 * time.Hour
	}
	return &AccountService{users: users, enabled: enabled, ttl: ttl}
}

func (s *AccountService) Enabled() bool { return s != nil && s.enabled }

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
	return UserRecord{ID: id, Username: username, IsAdmin: true, CreatedAt: createdAt}, nil
}

func (s *AccountService) Login(ctx context.Context, username, password string) (string, AccessClaims, error) {
	if !s.Enabled() {
		return "", AccessClaims{}, fmt.Errorf("authentication is disabled")
	}
	username = strings.TrimSpace(username)
	rec, encoded, err := s.users.LookupUser(ctx, username)
	if errors.Is(err, ErrUserNotFound) || err != nil || rec.DisabledAt != nil || !verifyPassword(encoded, password) {
		return "", AccessClaims{}, fmt.Errorf("invalid username or password")
	}
	claims := AccessClaims{Version: 2, Subject: rec.Username, ExpiresAt: time.Now().UTC().Add(s.ttl).Unix()}
	token, err := s.sign(ctx, claims)
	if err != nil {
		return "", AccessClaims{}, err
	}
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
	if err != nil || rec.DisabledAt != nil {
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
	return s.users.SetDatabasePermission(ctx, userID, databaseID, permission, time.Now().UTC())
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
	if err != nil || json.Unmarshal(payload, &claims) != nil || claims.Version != 2 || claims.Subject == "" {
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
	hash := argon2.IDKey([]byte(password), salt, 3, 64*1024, 2, 32)
	return fmt.Sprintf("argon2id$v=19$m=65536,t=3,p=2$%s$%s", base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(hash)), nil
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
