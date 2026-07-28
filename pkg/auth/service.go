package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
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

// TokenRecord is a stored token (never includes plaintext secret).
type TokenRecord struct {
	ID        int64
	Name      string
	Role      Role
	CreatedAt time.Time
	RevokedAt *time.Time
}

// Service validates and manages API tokens in SQLite.
type Service struct {
	db      *sql.DB
	enabled bool
	nonces  *nonceCache
}

// NewService creates a token auth service on the meta database.
func NewService(db *sql.DB, enabled bool) *Service {
	s := &Service{db: db, enabled: enabled}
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
	var rec TokenRecord
	var hashHex string
	var created, revoked sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, role, token_hash, created_at, revoked_at
		FROM api_tokens WHERE name = ?`, name,
	).Scan(&rec.ID, &rec.Name, &rec.Role, &hashHex, &created, &revoked)
	if err == sql.ErrNoRows {
		return TokenRecord{}, "", fmt.Errorf("invalid token")
	}
	if err != nil {
		return TokenRecord{}, "", err
	}
	if revoked.Valid {
		return TokenRecord{}, "", fmt.Errorf("token revoked")
	}
	if created.Valid {
		rec.CreatedAt, _ = time.Parse(time.RFC3339, created.String)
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
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO api_tokens(token_hash, name, role, created_at)
		VALUES (?, ?, ?, ?)`, hash, name, string(role), now)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return "", TokenRecord{}, fmt.Errorf("token name %q already exists", name)
		}
		return "", TokenRecord{}, err
	}
	id, _ := res.LastInsertId()
	rec = TokenRecord{ID: id, Name: name, Role: role, CreatedAt: time.Now().UTC()}
	return plaintext, rec, nil
}

// ListTokens returns active and revoked token metadata.
func (s *Service) ListTokens(ctx context.Context) ([]TokenRecord, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, role, created_at, revoked_at
		FROM api_tokens ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TokenRecord
	for rows.Next() {
		var rec TokenRecord
		var created string
		var revoked sql.NullString
		if err := rows.Scan(&rec.ID, &rec.Name, &rec.Role, &created, &revoked); err != nil {
			return nil, err
		}
		rec.CreatedAt, _ = time.Parse(time.RFC3339, created)
		if revoked.Valid {
			t, _ := time.Parse(time.RFC3339, revoked.String)
			rec.RevokedAt = &t
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// RevokeByID marks a token revoked.
func (s *Service) RevokeByID(ctx context.Context, id int64) error {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.ExecContext(ctx, `UPDATE api_tokens SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, now, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("token %d not found or already revoked", id)
	}
	return nil
}

// ActiveCount returns non-revoked token count.
func (s *Service) ActiveCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM api_tokens WHERE revoked_at IS NULL`).Scan(&n)
	return n, err
}

// Allows checks whether role may perform method on path.
func Allows(role Role, method, path string) bool {
	if role == RoleAdmin {
		return true
	}
	if isAdminAPIPath(path) {
		return false
	}
	if method == httpMethodGet || method == httpMethodHead {
		return role == RoleRead || role == RoleWrite
	}
	return role == RoleWrite
}

func isAdminAPIPath(path string) bool {
	if strings.HasPrefix(path, "/api/v1/admin/") {
		return true
	}
	const databasesPrefix = "/api/v1/databases/"
	if !strings.HasPrefix(path, databasesPrefix) {
		return false
	}
	rest := strings.TrimPrefix(path, databasesPrefix)
	slash := strings.IndexByte(rest, '/')
	return slash >= 0 && strings.HasPrefix(rest[slash:], "/admin/")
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
