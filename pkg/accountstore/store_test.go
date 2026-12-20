package accountstore

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/EEG-DB/eeg-db/pkg/auth"
	"github.com/stretchr/testify/require"
)

func TestAccountStoreSecuresFilesAndEnforcesForeignKeys(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "accounts")
	store, err := NewAccountStore(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	dirInfo, err := os.Stat(dir)
	require.NoError(t, err)
	require.True(t, dirInfo.IsDir())
	dbInfo, err := os.Stat(filepath.Join(dir, accountDBFile))
	require.NoError(t, err)
	require.True(t, dbInfo.Mode().IsRegular())
	if runtime.GOOS != "windows" {
		require.Equal(t, os.FileMode(0700), dirInfo.Mode().Perm())
		require.Equal(t, os.FileMode(0600), dbInfo.Mode().Perm())
	}
	_, err = store.db.ExecContext(context.Background(), `
INSERT INTO database_permissions(user_id, database_id, permission, created_at, updated_at)
VALUES (999, 'missing', 'read', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`)
	require.Error(t, err)
}

func TestAccountStoreInitializesAndReopens(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "账户 #1")
	store, err := NewAccountStore(dir)
	require.NoError(t, err)
	var version, tables int
	require.NoError(t, store.db.QueryRowContext(context.Background(), `PRAGMA user_version`).Scan(&version))
	require.Equal(t, accountSchemaVersion, version)
	require.NoError(t, store.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('users','database_permissions','auth_settings','account_sessions')`).Scan(&tables))
	require.Equal(t, 4, tables)
	_, err = store.db.ExecContext(context.Background(), `INSERT INTO auth_settings(key,value) VALUES ('test','preserved')`)
	require.NoError(t, err)
	require.NoError(t, store.Close())
	store, err = NewAccountStore(dir)
	require.NoError(t, err)
	defer store.Close()
	var value string
	require.NoError(t, store.db.QueryRowContext(context.Background(), `SELECT value FROM auth_settings WHERE key='test'`).Scan(&value))
	require.Equal(t, "preserved", value)
}

func TestAccountStoreRejectsUnsupportedSchema(t *testing.T) {
	for _, setup := range []string{`PRAGMA user_version = 1`, `PRAGMA user_version = 2`, `PRAGMA user_version = 99`, `CREATE TABLE unrelated(value TEXT)`} {
		t.Run(setup, func(t *testing.T) {
			dir := t.TempDir()
			db, err := openSQLite(context.Background(), filepath.Join(dir, accountDBFile), sqliteOptions{})
			require.NoError(t, err)
			_, err = db.ExecContext(context.Background(), setup)
			require.NoError(t, err)
			require.NoError(t, db.Close())
			store, err := NewAccountStore(dir)
			require.Error(t, err)
			require.Nil(t, store)
		})
	}
}

func TestExtendSessionIsMonotonicAndCannotReviveCredentials(t *testing.T) {
	ctx := context.Background()
	store, err := NewAccountStore(t.TempDir())
	require.NoError(t, err)
	defer store.Close()
	repo := store.UserRepository()
	now := time.Now().UTC()
	uid, err := repo.CreateUser(ctx, "reader", "test", false, now)
	require.NoError(t, err)
	require.NoError(t, repo.CreateSession(ctx, auth.SessionRecord{ID: "session", UserID: uid, CreatedAt: now, ExpiresAt: now.Add(time.Minute)}))
	extend := func(version int, at, deadline time.Time) bool {
		ok, err := repo.ExtendSession(ctx, "session", uid, version, at, deadline)
		require.NoError(t, err)
		return ok
	}
	latest := now.Add(3 * time.Minute)
	require.True(t, extend(1, now, latest))
	require.True(t, extend(1, now, now.Add(2*time.Minute)))
	expires, err := repo.SessionExpiry(ctx, "session", uid)
	require.NoError(t, err)
	require.Equal(t, latest, expires)
	require.False(t, extend(1, latest, latest.Add(time.Minute)))
	require.False(t, extend(2, now, latest.Add(time.Minute)))
	_, err = repo.RevokeSession(ctx, "session", now)
	require.NoError(t, err)
	require.False(t, extend(1, now, latest.Add(time.Minute)))
}
