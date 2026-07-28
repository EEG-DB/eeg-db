package server

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/eegdb/eegdb/pkg/db"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOpenCreatesDefaultDatabaseUnderDatabasesDir(t *testing.T) {
	root := t.TempDir()
	srv, err := Open(db.Options{DataDir: root})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })

	require.NotNil(t, srv.Database())
	_, err = os.Stat(filepath.Join(root, databasesDirName, defaultDatabaseName, "meta", "meta.db"))
	require.NoError(t, err)
	names, err := srv.ListDatabases()
	require.NoError(t, err)
	assert.Equal(t, []string{defaultDatabaseName}, names)
}

func TestCreateAndOpenDatabase(t *testing.T) {
	root := t.TempDir()
	srv, err := Open(db.Options{DataDir: root})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })

	other, err := srv.CreateDatabase("lab2")
	require.NoError(t, err)
	require.NotNil(t, other)

	_, err = os.Stat(filepath.Join(root, databasesDirName, "lab2", "meta", "meta.db"))
	require.NoError(t, err)
	assert.Equal(t, other, srv.DatabaseByName("lab2"))
	names, err := srv.ListDatabases()
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{defaultDatabaseName, "lab2"}, names)

	_, err = srv.CreateDatabase("lab2")
	require.ErrorIs(t, err, ErrDatabaseExists)
	assert.Equal(t, other, mustOpenDatabase(t, srv, "lab2"))
}

func TestOpenDatabaseDoesNotCreateMissingDatabase(t *testing.T) {
	srv, err := Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })

	_, err = srv.OpenDatabase("missing")
	require.ErrorIs(t, err, ErrDatabaseNotFound)
}

func TestListDatabasesIncludesClosedPersistentDatabases(t *testing.T) {
	root := t.TempDir()
	srv, err := Open(db.Options{DataDir: root})
	require.NoError(t, err)
	_, err = srv.CreateDatabase("lab2")
	require.NoError(t, err)
	require.NoError(t, srv.Close())

	reopened, err := Open(db.Options{DataDir: root})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reopened.Close()) })

	names, err := reopened.ListDatabases()
	require.NoError(t, err)
	assert.Equal(t, []string{"default", "lab2"}, names)
	assert.Nil(t, reopened.DatabaseByName("lab2"))
	require.NotNil(t, mustOpenDatabase(t, reopened, "lab2"))
}

func TestDeleteDatabase(t *testing.T) {
	root := t.TempDir()
	srv, err := Open(db.Options{DataDir: root})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })
	_, err = srv.CreateDatabase("lab2")
	require.NoError(t, err)

	require.NoError(t, srv.DeleteDatabase("lab2"))
	assert.Nil(t, srv.DatabaseByName("lab2"))
	_, err = os.Stat(filepath.Join(root, databasesDirName, "lab2"))
	require.ErrorIs(t, err, os.ErrNotExist)
	require.ErrorIs(t, srv.DeleteDatabase("lab2"), ErrDatabaseNotFound)
	require.ErrorIs(t, srv.DeleteDatabase(defaultDatabaseName), ErrCannotDeleteDefault)
}

func TestDatabaseNameValidation(t *testing.T) {
	srv, err := Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })

	for _, name := range []string{"", "../escape", "_hidden", "with space", "a.b"} {
		_, err := srv.CreateDatabase(name)
		require.ErrorIs(t, err, ErrInvalidDatabaseName, name)
	}
	for _, name := range []string{"lab", "lab-2", "lab_2", "Lab2"} {
		_, err := srv.CreateDatabase(name)
		require.NoError(t, err, name)
	}
}

func TestDatabaseLeasePreventsDeletion(t *testing.T) {
	srv, err := Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })
	_, err = srv.CreateDatabase("leased")
	require.NoError(t, err)

	lease, err := srv.AcquireDatabase("leased")
	require.NoError(t, err)
	require.ErrorIs(t, srv.DeleteDatabase("leased"), ErrDatabaseBusy)

	lease.Release()
	require.NoError(t, srv.DeleteDatabase("leased"))
}

func TestServerCloseWaitsForDatabaseLease(t *testing.T) {
	srv, err := Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	lease, err := srv.AcquireDatabase(defaultDatabaseName)
	require.NoError(t, err)

	started := make(chan struct{})
	closed := make(chan error, 1)
	go func() {
		close(started)
		closed <- srv.Close()
	}()
	<-started
	select {
	case err := <-closed:
		t.Fatalf("server closed with an active lease: %v", err)
	default:
	}
	lease.Release()
	require.NoError(t, <-closed)
}

func TestConcurrentAcquireSharesOneRuntimeHandle(t *testing.T) {
	srv, err := Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })
	_, err = srv.CreateDatabase("shared")
	require.NoError(t, err)

	const count = 16
	handles := make(chan *db.Database, count)
	var wg sync.WaitGroup
	for range count {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lease, acquireErr := srv.AcquireDatabase("shared")
			require.NoError(t, acquireErr)
			handles <- lease.Database
			lease.Release()
		}()
	}
	wg.Wait()
	close(handles)
	var first *db.Database
	for handle := range handles {
		if first == nil {
			first = handle
		}
		assert.Same(t, first, handle)
	}
}

func mustOpenDatabase(t *testing.T, srv *Server, name string) *db.Database {
	t.Helper()
	database, err := srv.OpenDatabase(name)
	require.NoError(t, err)
	return database
}
