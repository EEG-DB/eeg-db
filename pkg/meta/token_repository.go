package meta

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	sqliteinfra "github.com/eegdb/eegdb/internal/sqlite"
	"github.com/eegdb/eegdb/pkg/auth"
)

const tokenSchema = `
CREATE TABLE IF NOT EXISTS api_tokens (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    token_hash  TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL UNIQUE,
    role        TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    revoked_at  TEXT
);

CREATE INDEX IF NOT EXISTS idx_api_tokens_active ON api_tokens(revoked_at);
`

type tokenRepository struct {
	db *sqliteinfra.Handle
}

// TokenStore owns process-scoped token persistence independently of tenant
// database metadata.
type TokenStore struct {
	db *sqliteinfra.Handle
}

// NewTokenStore opens a token-only SQLite store beneath basePath.
func NewTokenStore(basePath string) (*TokenStore, error) {
	if err := os.MkdirAll(basePath, 0o750); err != nil {
		return nil, fmt.Errorf("create token store directory: %w", err)
	}
	db, err := sqliteinfra.Open(context.Background(), filepath.Join(basePath, metaDBFile), sqliteinfra.Options{})
	if err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(context.Background(), tokenSchema+userSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("initialize token store: %w", err)
	}
	return &TokenStore{db: db}, nil
}

// TokenRepository returns the process token persistence adapter.
func (s *TokenStore) TokenRepository() auth.TokenRepository {
	return &tokenRepository{db: s.db}
}

// Close releases the token store.
func (s *TokenStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// TokenRepository returns the token persistence adapter backed by meta.db.
func (s *Store) TokenRepository() auth.TokenRepository {
	return &tokenRepository{db: s.db}
}

func (r *tokenRepository) LookupByName(ctx context.Context, name string) (auth.TokenRecord, string, error) {
	var rec auth.TokenRecord
	var hashHex string
	var created string
	var revoked sql.NullString
	err := r.db.QueryRowContext(ctx, `
		SELECT id, name, role, token_hash, created_at, revoked_at
		FROM api_tokens
		WHERE name = ?`,
		name,
	).Scan(&rec.ID, &rec.Name, &rec.Role, &hashHex, &created, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.TokenRecord{}, "", auth.ErrTokenNotFound
	}
	if err != nil {
		return auth.TokenRecord{}, "", err
	}
	rec.CreatedAt, _ = time.Parse(time.RFC3339, created)
	if revoked.Valid {
		revokedAt, _ := time.Parse(time.RFC3339, revoked.String)
		rec.RevokedAt = &revokedAt
	}
	return rec, hashHex, nil
}

func (r *tokenRepository) Create(ctx context.Context, hash, name string, role auth.Role, createdAt time.Time) (int64, error) {
	var id int64
	err := r.db.Update(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
			INSERT INTO api_tokens(token_hash, name, role, created_at)
			VALUES (?, ?, ?, ?)`,
			hash, name, string(role), createdAt.UTC().Format(time.RFC3339),
		)
		if err != nil {
			return err
		}
		id, err = result.LastInsertId()
		return err
	})
	if err != nil {
		return 0, err
	}
	return id, nil
}

func (r *tokenRepository) List(ctx context.Context) ([]auth.TokenRecord, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, name, role, created_at, revoked_at
		FROM api_tokens
		ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var records []auth.TokenRecord
	for rows.Next() {
		var rec auth.TokenRecord
		var created string
		var revoked sql.NullString
		if err := rows.Scan(&rec.ID, &rec.Name, &rec.Role, &created, &revoked); err != nil {
			return nil, err
		}
		rec.CreatedAt, _ = time.Parse(time.RFC3339, created)
		if revoked.Valid {
			revokedAt, _ := time.Parse(time.RFC3339, revoked.String)
			rec.RevokedAt = &revokedAt
		}
		records = append(records, rec)
	}
	return records, rows.Err()
}

func (r *tokenRepository) Revoke(ctx context.Context, id int64, revokedAt time.Time) (bool, error) {
	var affected int64
	err := r.db.Update(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx,
			`UPDATE api_tokens SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`,
			revokedAt.UTC().Format(time.RFC3339), id,
		)
		if err != nil {
			return err
		}
		affected, err = result.RowsAffected()
		return err
	})
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

func (r *tokenRepository) ActiveCount(ctx context.Context) (int, error) {
	var count int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM api_tokens WHERE revoked_at IS NULL`,
	).Scan(&count)
	return count, err
}
