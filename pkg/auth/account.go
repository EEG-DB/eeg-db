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
	ID         int64      `json:"id"`
	Username   string     `json:"username"`
	Role       Role       `json:"role"`
	CreatedAt  time.Time  `json:"created_at"`
	DisabledAt *time.Time `json:"disabled_at,omitempty"`
}

var ErrUserNotFound = errors.New("user not found")

// UserRepository persists user accounts and the signing key for short-lived
// access tokens. Each database has its own user and signing-key namespace.
type UserRepository interface {
	LookupUser(ctx context.Context, username string) (UserRecord, string, error)
	CreateUser(ctx context.Context, username, passwordHash string, role Role, createdAt time.Time) (int64, error)
	ListUsers(ctx context.Context) ([]UserRecord, error)
	DisableUser(ctx context.Context, id int64, disabledAt time.Time) (disabled bool, lastAdmin bool, err error)
	SessionSigningKey(ctx context.Context) ([]byte, error)
}

// AccessClaims are signed into an access token. DatabaseID identifies the
// account/signing-key scope; read/write authorization remains in that scope,
// while a verified administrator is authorized globally.
type AccessClaims struct {
	Subject    string `json:"sub"`
	Role       Role   `json:"role"`
	DatabaseID string `json:"db"`
	ExpiresAt  int64  `json:"exp"`
}

// AccountService authenticates passwords and signs/verifies short-lived
// access tokens. Passwords never leave this service except at login time over
// TLS; they are stored using Argon2id.
type AccountService struct {
	users      UserRepository
	enabled    bool
	databaseID string
	ttl        time.Duration
}

const maxAccessTokenSize = 4096

func NewAccountService(users UserRepository, enabled bool, databaseID string, ttl time.Duration) *AccountService {
	if ttl <= 0 {
		ttl = 8 * time.Hour
	}
	return &AccountService{users: users, enabled: enabled, databaseID: databaseID, ttl: ttl}
}

func (s *AccountService) Enabled() bool { return s != nil && s.enabled }

func (s *AccountService) CreateUser(ctx context.Context, username, password string, role Role) (UserRecord, error) {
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
	if err := validateRole(role); err != nil {
		return UserRecord{}, err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return UserRecord{}, err
	}
	createdAt := time.Now().UTC()
	id, err := s.users.CreateUser(ctx, username, hash, role, createdAt)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return UserRecord{}, fmt.Errorf("username %q already exists", username)
		}
		return UserRecord{}, err
	}
	return UserRecord{ID: id, Username: username, Role: role, CreatedAt: createdAt}, nil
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
	claims := AccessClaims{Subject: rec.Username, Role: rec.Role, DatabaseID: s.databaseID, ExpiresAt: time.Now().UTC().Add(s.ttl).Unix()}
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
	if err != nil || claims.DatabaseID != s.databaseID || claims.ExpiresAt <= time.Now().UTC().Unix() {
		return UserRecord{}, fmt.Errorf("invalid or expired access token")
	}
	rec, _, err := s.users.LookupUser(ctx, claims.Subject)
	if err != nil || rec.DisabledAt != nil || rec.Role != claims.Role {
		return UserRecord{}, fmt.Errorf("invalid or expired access token")
	}
	return rec, nil
}

func (s *AccountService) ListUsers(ctx context.Context) ([]UserRecord, error) {
	return s.users.ListUsers(ctx)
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
		if user.DisabledAt == nil && user.Role == RoleAdmin {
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
	if err != nil || json.Unmarshal(payload, &claims) != nil || claims.Subject == "" || validateRole(claims.Role) != nil {
		return AccessClaims{}, errors.New("invalid access token claims")
	}
	return claims, nil
}

// AccessTokenScope returns the unverified scope carried by a token. Callers
// must use it only to select the account service that subsequently verifies
// the signature, expiry, account status, and role.
func AccessTokenScope(token string) (string, error) {
	if len(token) == 0 || len(token) > maxAccessTokenSize {
		return "", errors.New("malformed access token")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", errors.New("malformed access token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", errors.New("invalid access token claims")
	}
	var claims AccessClaims
	if json.Unmarshal(payload, &claims) != nil || strings.TrimSpace(claims.DatabaseID) == "" {
		return "", errors.New("invalid access token claims")
	}
	return claims.DatabaseID, nil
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
