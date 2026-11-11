package accountstore

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAccountStoreSecuresFilesAndEnforcesForeignKeys(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "accounts")
	store, err := NewAccountStore(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	dirInfo, err := os.Stat(dir)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o700), dirInfo.Mode().Perm())
	dbInfo, err := os.Stat(filepath.Join(dir, accountDBFile))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), dbInfo.Mode().Perm())
	_, err = store.db.ExecContext(context.Background(), `
INSERT INTO database_permissions(user_id, database_id, permission, created_at, updated_at)
VALUES (999, 'missing', 'read', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`)
	require.Error(t, err)
}

func TestAccountStoreMigratesLegacyRoleColumn(t *testing.T) {
	dir := t.TempDir()
	db, err := openSQLite(context.Background(), filepath.Join(dir, accountDBFile), sqliteOptions{})
	require.NoError(t, err)
	_, err = db.ExecContext(context.Background(), `
CREATE TABLE users (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 username TEXT NOT NULL UNIQUE,
 password_hash TEXT NOT NULL,
 role TEXT NOT NULL,
 created_at TEXT NOT NULL,
 disabled_at TEXT
);
CREATE INDEX idx_users_active ON users(disabled_at);
CREATE TABLE auth_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO users(username,password_hash,role,created_at) VALUES
 ('old-admin','hash','admin','2026-01-01T00:00:00Z'),
 ('old-reader','hash','read','2026-01-01T00:00:00Z');`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	store, err := NewAccountStore(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	var admin, reader bool
	require.NoError(t, store.db.QueryRowContext(context.Background(), `SELECT is_admin FROM users WHERE username='old-admin'`).Scan(&admin))
	require.NoError(t, store.db.QueryRowContext(context.Background(), `SELECT is_admin FROM users WHERE username='old-reader'`).Scan(&reader))
	require.True(t, admin)
	require.False(t, reader)
	var oldRoleColumn, permissionsTable int
	require.NoError(t, store.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM pragma_table_info('users') WHERE name='role'`).Scan(&oldRoleColumn))
	require.NoError(t, store.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='database_permissions'`).Scan(&permissionsTable))
	require.Zero(t, oldRoleColumn)
	require.Equal(t, 1, permissionsTable)
}

func TestAccountStoreAddsTokenVersionToCurrentUsers(t *testing.T) {
	dir := t.TempDir()
	db, err := openSQLite(context.Background(), filepath.Join(dir, accountDBFile), sqliteOptions{})
	require.NoError(t, err)
	_, err = db.ExecContext(context.Background(), `
CREATE TABLE users (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 username TEXT NOT NULL UNIQUE,
 password_hash TEXT NOT NULL,
 is_admin INTEGER NOT NULL DEFAULT 0,
 created_at TEXT NOT NULL,
 disabled_at TEXT
);
CREATE TABLE auth_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	store, err := NewAccountStore(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	var tokenVersionColumn, version, sessionsTable int
	require.NoError(t, store.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM pragma_table_info('users') WHERE name='token_version'`).Scan(&tokenVersionColumn))
	require.Equal(t, 1, tokenVersionColumn)
	require.NoError(t, store.db.QueryRowContext(context.Background(), `PRAGMA user_version`).Scan(&version))
	require.Equal(t, accountSchemaVersion, version)
	require.NoError(t, store.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='account_sessions'`).Scan(&sessionsTable))
	require.Equal(t, 1, sessionsTable)
}
