package meta

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	sqliteinfra "github.com/eegdb/eegdb/internal/sqlite"
	"github.com/eegdb/eegdb/pkg/auth"
)

const userSchema = `
CREATE TABLE IF NOT EXISTS users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL,
    created_at TEXT NOT NULL,
    disabled_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_users_active ON users(disabled_at);
CREATE TABLE IF NOT EXISTS auth_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
`

type userRepository struct{ db *sqliteinfra.Handle }

func (s *Store) UserRepository() auth.UserRepository        { return &userRepository{db: s.db} }
func (s *AccountStore) UserRepository() auth.UserRepository { return &userRepository{db: s.db} }

func (r *userRepository) LookupUser(ctx context.Context, username string) (auth.UserRecord, string, error) {
	var rec auth.UserRecord
	var hash, created string
	var disabled sql.NullString
	err := r.db.QueryRowContext(ctx, `SELECT id, username, password_hash, role, created_at, disabled_at FROM users WHERE username = ?`, username).Scan(&rec.ID, &rec.Username, &hash, &rec.Role, &created, &disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.UserRecord{}, "", auth.ErrUserNotFound
	}
	if err != nil {
		return auth.UserRecord{}, "", err
	}
	rec.CreatedAt, _ = time.Parse(time.RFC3339, created)
	if disabled.Valid {
		t, _ := time.Parse(time.RFC3339, disabled.String)
		rec.DisabledAt = &t
	}
	return rec, hash, nil
}

func (r *userRepository) CreateUser(ctx context.Context, username, hash string, role auth.Role, createdAt time.Time) (int64, error) {
	var id int64
	err := r.db.Update(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `INSERT INTO users(username, password_hash, role, created_at) VALUES (?, ?, ?, ?)`, username, hash, string(role), createdAt.Format(time.RFC3339))
		if err != nil {
			return err
		}
		id, err = result.LastInsertId()
		return err
	})
	return id, err
}

func (r *userRepository) ListUsers(ctx context.Context) ([]auth.UserRecord, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, username, role, created_at, disabled_at FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var users []auth.UserRecord
	for rows.Next() {
		var rec auth.UserRecord
		var created string
		var disabled sql.NullString
		if err := rows.Scan(&rec.ID, &rec.Username, &rec.Role, &created, &disabled); err != nil {
			return nil, err
		}
		rec.CreatedAt, _ = time.Parse(time.RFC3339, created)
		if disabled.Valid {
			t, _ := time.Parse(time.RFC3339, disabled.String)
			rec.DisabledAt = &t
		}
		users = append(users, rec)
	}
	return users, rows.Err()
}

func (r *userRepository) DisableUser(ctx context.Context, id int64, disabledAt time.Time) (bool, bool, error) {
	var n int64
	var lastAdmin bool
	err := r.db.Update(ctx, func(tx *sql.Tx) error {
		var role string
		var disabled sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT role, disabled_at FROM users WHERE id = ?`, id).Scan(&role, &disabled)
		if errors.Is(err, sql.ErrNoRows) || disabled.Valid {
			return nil
		}
		if err != nil {
			return err
		}
		if role == string(auth.RoleAdmin) {
			var admins int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = ? AND disabled_at IS NULL`, string(auth.RoleAdmin)).Scan(&admins); err != nil {
				return err
			}
			if admins <= 1 {
				lastAdmin = true
				return nil
			}
		}
		result, err := tx.ExecContext(ctx, `UPDATE users SET disabled_at = ? WHERE id = ? AND disabled_at IS NULL`, disabledAt.Format(time.RFC3339), id)
		if err != nil {
			return err
		}
		n, err = result.RowsAffected()
		return err
	})
	return n > 0, lastAdmin, err
}

func (r *userRepository) SessionSigningKey(ctx context.Context) ([]byte, error) {
	var encoded string
	err := r.db.QueryRowContext(ctx, `SELECT value FROM auth_settings WHERE key = 'session_signing_key'`).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		encoded = hex.EncodeToString(key)
		err = r.db.Update(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO auth_settings(key, value) VALUES ('session_signing_key', ?)`, encoded)
			return err
		})
		if err != nil {
			return nil, fmt.Errorf("create session signing key: %w", err)
		}
		if err = r.db.QueryRowContext(ctx, `SELECT value FROM auth_settings WHERE key = 'session_signing_key'`).Scan(&encoded); err != nil {
			return nil, fmt.Errorf("read session signing key: %w", err)
		}
	} else if err != nil {
		return nil, err
	}
	key, err := hex.DecodeString(encoded)
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("invalid session signing key")
	}
	return key, nil
}
