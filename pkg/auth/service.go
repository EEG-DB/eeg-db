package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Role defines API access level.
type Role string

const (
	RoleRead  Role = "read"
	RoleWrite Role = "write"
	RoleAdmin Role = "admin"
)

// Permission is a protocol-independent access requirement.
type Permission uint8

const (
	PermissionRead Permission = iota + 1
	PermissionWrite
	PermissionAdmin
)

// TokenRecord is a stored token (never includes plaintext secret).
type TokenRecord struct {
	ID        int64
	Name      string
	Role      Role
	CreatedAt time.Time
	RevokedAt *time.Time
}

// ErrTokenNotFound is returned by token repositories for unknown names.
var ErrTokenNotFound = errors.New("token not found")

// TokenRepository persists token hashes and metadata.
type TokenRepository interface {
	LookupByName(ctx context.Context, name string) (TokenRecord, string, error)
	Create(ctx context.Context, hash, name string, role Role, createdAt time.Time) (int64, error)
	List(ctx context.Context) ([]TokenRecord, error)
	Revoke(ctx context.Context, id int64, revokedAt time.Time) (bool, error)
	ActiveCount(ctx context.Context) (int, error)
}

// Service validates and manages API tokens.
type Service struct {
	tokens  TokenRepository
	enabled bool
	nonces  *nonceCache
}

// NewService creates a token auth service.
func NewService(tokens TokenRepository, enabled bool) *Service {
	s := &Service{tokens: tokens, enabled: enabled}
	if enabled {
		s.nonces = newNonceCache()
	}
	return s
}

func (s *Service) Enabled() bool { return s != nil && s.enabled }

// IssueNonce returns a single-use nonce for HTTP proof auth.
func (s *Service) IssueNonce() ([]byte, error) {
	if !s.Enabled() {
		return nil, fmt.Errorf("auth disabled")
	}
	return s.nonces.issue()
}

// ValidateProof checks name + nonce + proof (never accepts plaintext token on the wire).
func (s *Service) ValidateProof(ctx context.Context, name string, nonce, proof []byte) (TokenRecord, error) {
	if !s.Enabled() {
		return TokenRecord{Name: "anonymous", Role: RoleAdmin}, nil
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return TokenRecord{}, fmt.Errorf("missing token name")
	}
	if len(proof) != ProofSize {
		return TokenRecord{}, fmt.Errorf("invalid proof")
	}
	if err := s.nonces.consume(nonce); err != nil {
		return TokenRecord{}, err
	}
	rec, hashHex, err := s.lookupByName(ctx, name)
	if err != nil {
		return TokenRecord{}, err
	}
	hashBytes, err := hex.DecodeString(hashHex)
	if err != nil || len(hashBytes) != sha256.Size {
		return TokenRecord{}, fmt.Errorf("invalid token record")
	}
	expected := ComputeProof(hashBytes, nonce)
	if !proofEqual(proof, expected[:]) {
		return TokenRecord{}, fmt.Errorf("invalid proof")
	}
	return rec, nil
}

// ValidateTCPProof validates TCP auth proof (nonce from handshake, single connection use).
func (s *Service) ValidateTCPProof(ctx context.Context, name string, nonce, proof []byte) (TokenRecord, error) {
	if !s.Enabled() {
		return TokenRecord{Name: "anonymous", Role: RoleAdmin}, nil
	}
	name = strings.TrimSpace(name)
	if name == "" || len(nonce) != NonceSize || len(proof) != ProofSize {
		return TokenRecord{}, fmt.Errorf("invalid auth proof")
	}
	rec, hashHex, err := s.lookupByName(ctx, name)
	if err != nil {
		return TokenRecord{}, err
	}
	hashBytes, err := hex.DecodeString(hashHex)
	if err != nil || len(hashBytes) != sha256.Size {
		return TokenRecord{}, fmt.Errorf("invalid token record")
	}
	expected := ComputeProof(hashBytes, nonce)
	if !proofEqual(proof, expected[:]) {
		return TokenRecord{}, fmt.Errorf("invalid proof")
	}
	return rec, nil
}

func (s *Service) lookupByName(ctx context.Context, name string) (TokenRecord, string, error) {
	rec, hashHex, err := s.tokens.LookupByName(ctx, name)
	if errors.Is(err, ErrTokenNotFound) {
		return TokenRecord{}, "", fmt.Errorf("invalid token")
	}
	if err != nil {
		return TokenRecord{}, "", err
	}
	if rec.RevokedAt != nil {
		return TokenRecord{}, "", fmt.Errorf("token revoked")
	}
	return rec, hashHex, nil
}

// CreateToken generates a new token, stores its hash, and returns the plaintext once.
func (s *Service) CreateToken(ctx context.Context, name string, role Role) (plaintext string, rec TokenRecord, err error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", TokenRecord{}, fmt.Errorf("token name required")
	}
	if err := validateRole(role); err != nil {
		return "", TokenRecord{}, err
	}
	plaintext, err = generateToken()
	if err != nil {
		return "", TokenRecord{}, err
	}
	hash := hashToken(plaintext)
	createdAt := time.Now().UTC()
	id, err := s.tokens.Create(ctx, hash, name, role, createdAt)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return "", TokenRecord{}, fmt.Errorf("token name %q already exists", name)
		}
		return "", TokenRecord{}, err
	}
	rec = TokenRecord{ID: id, Name: name, Role: role, CreatedAt: createdAt}
	return plaintext, rec, nil
}

// ListTokens returns active and revoked token metadata.
func (s *Service) ListTokens(ctx context.Context) ([]TokenRecord, error) {
	return s.tokens.List(ctx)
}

// RevokeByID marks a token revoked.
func (s *Service) RevokeByID(ctx context.Context, id int64) error {
	revoked, err := s.tokens.Revoke(ctx, id, time.Now().UTC())
	if err != nil {
		return err
	}
	if !revoked {
		return fmt.Errorf("token %d not found or already revoked", id)
	}
	return nil
}

// ActiveCount returns non-revoked token count.
func (s *Service) ActiveCount(ctx context.Context) (int, error) {
	return s.tokens.ActiveCount(ctx)
}

// Allows reports whether role satisfies a protocol-independent permission.
func Allows(role Role, permission Permission) bool {
	if role == RoleAdmin {
		return true
	}
	switch permission {
	case PermissionRead:
		return role == RoleRead || role == RoleWrite
	case PermissionWrite:
		return role == RoleWrite
	case PermissionAdmin:
		return false
	default:
		return false
	}
}

func httpPermission(method, path string) Permission {
	if strings.HasPrefix(path, "/api/v1/admin/") {
		return PermissionAdmin
	}
	const databasesPrefix = "/api/v1/databases/"
	if strings.HasPrefix(path, databasesPrefix) {
		rest := strings.TrimPrefix(path, databasesPrefix)
		slash := strings.IndexByte(rest, '/')
		if slash >= 0 && strings.HasPrefix(rest[slash:], "/admin/") {
			return PermissionAdmin
		}
	}
	if method == httpMethodGet || method == httpMethodHead {
		return PermissionRead
	}
	return PermissionWrite
}

const httpMethodGet = "GET"
const httpMethodHead = "HEAD"

func validateRole(role Role) error {
	switch role {
	case RoleRead, RoleWrite, RoleAdmin:
		return nil
	default:
		return fmt.Errorf("invalid role %q (want read|write|admin)", role)
	}
}

func generateToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "eegdb_" + hex.EncodeToString(b), nil
}

func hashToken(plaintext string) string {
	sum := sha256.Sum256([]byte(plaintext))
	return hex.EncodeToString(sum[:])
}
