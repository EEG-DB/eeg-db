package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOpenCreatesDefaultDatabaseUnderDatabasesDir(t *testing.T) {
	root := t.TempDir()
	srv, err := Open(db.Options{DataDir: root})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })

	lease, err := srv.AcquireDatabase(defaultDatabaseName)
	require.NoError(t, err)
	require.NotNil(t, lease.Database)
	lease.Release()
	_, err = os.Stat(filepath.Join(root, databasesDirName, defaultDatabaseName, "meta", "meta.db"))
	require.NoError(t, err)
	names, err := srv.ListDatabases()
	require.NoError(t, err)
	assert.Equal(t, []string{defaultDatabaseName}, names)
}

func TestCreateAndAcquireDatabase(t *testing.T) {
	root := t.TempDir()
	srv, err := Open(db.Options{DataDir: root})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })

	require.NoError(t, srv.CreateDatabase("lab2"))
	_, err = os.Stat(filepath.Join(root, databasesDirName, "lab2", "meta", "meta.db"))
	require.NoError(t, err)
	lease, err := srv.AcquireDatabase("lab2")
	require.NoError(t, err)
	require.NotNil(t, lease.Database)
	lease.Release()
	require.ErrorIs(t, srv.CreateDatabase("lab2"), ErrDatabaseExists)
}

func TestAcquireDoesNotCreateMissingDatabase(t *testing.T) {
	srv, err := Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })
	_, err = srv.AcquireDatabase("missing")
	require.ErrorIs(t, err, ErrDatabaseNotFound)
}

func TestListDatabasesIncludesPersistentClosedDatabases(t *testing.T) {
	root := t.TempDir()
	srv, err := Open(db.Options{DataDir: root})
	require.NoError(t, err)
	require.NoError(t, srv.CreateDatabase("lab2"))
	require.NoError(t, srv.Close())

	reopened, err := Open(db.Options{DataDir: root})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reopened.Close()) })
	names, err := reopened.ListDatabases()
	require.NoError(t, err)
	assert.Equal(t, []string{"default", "lab2"}, names)
	lease, err := reopened.AcquireDatabase("lab2")
	require.NoError(t, err)
	lease.Release()
}

func TestDeleteDatabase(t *testing.T) {
	root := t.TempDir()
	srv, err := Open(db.Options{DataDir: root})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })
	require.NoError(t, srv.CreateDatabase("lab2"))

	require.NoError(t, srv.DeleteDatabase("lab2"))
	_, err = os.Stat(filepath.Join(root, databasesDirName, "lab2"))
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = srv.AcquireDatabase("lab2")
	require.ErrorIs(t, err, ErrDatabaseNotFound)
	require.ErrorIs(t, srv.DeleteDatabase("lab2"), ErrDatabaseNotFound)
	require.ErrorIs(t, srv.DeleteDatabase(defaultDatabaseName), ErrCannotDeleteDefault)
}

func TestDatabaseLifecycleNotifications(t *testing.T) {
	srv, err := Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })
	events := make(chan DatabaseLifecycleEvent, 2)
	unsubscribe := srv.SubscribeDatabaseLifecycle(func(event DatabaseLifecycleEvent) {
		events <- event
	})
	defer unsubscribe()

	require.NoError(t, srv.CreateDatabase("lifecycle"))
	assert.Equal(t, DatabaseLifecycleEvent{Type: DatabaseCreated, Name: "lifecycle"}, <-events)
	require.NoError(t, srv.DeleteDatabase("lifecycle"))
	assert.Equal(t, DatabaseLifecycleEvent{Type: DatabaseDeleted, Name: "lifecycle"}, <-events)
}

func TestProcessAuthIsIndependentAndPersistent(t *testing.T) {
	root := t.TempDir()
	srv, err := Open(db.Options{DataDir: root, AuthEnabled: true})
	require.NoError(t, err)

	processAuth, err := srv.ProcessAuth()
	require.NoError(t, err)
	processUser, err := processAuth.CreateUser(context.Background(), "process-admin", "process-admin-password", auth.RoleAdmin)
	require.NoError(t, err)

	lease, err := srv.AcquireDatabase("default")
	require.NoError(t, err)
	databaseUser, err := lease.Database.Runtime().Auth().CreateUser(
		context.Background(), "database-admin", "database-admin-password", auth.RoleAdmin,
	)
	require.NoError(t, err)
	lease.Release()
	require.NotEqual(t, processUser.ID, int64(0))
	require.NotEqual(t, databaseUser.ID, int64(0))
	require.NoError(t, srv.Close())

	reopened, err := Open(db.Options{DataDir: root, AuthEnabled: true})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reopened.Close()) })
	processAuth, err = reopened.ProcessAuth()
	require.NoError(t, err)
	processUsers, err := processAuth.ListUsers(context.Background())
	require.NoError(t, err)
	require.Len(t, processUsers, 1)
	require.Equal(t, "process-admin", processUsers[0].Username)

	lease, err = reopened.AcquireDatabase("default")
	require.NoError(t, err)
	defer lease.Release()
	databaseUsers, err := lease.Database.Runtime().Auth().ListUsers(context.Background())
	require.NoError(t, err)
	require.Len(t, databaseUsers, 1)
	require.Equal(t, "database-admin", databaseUsers[0].Username)
}

func TestDatabaseNameValidation(t *testing.T) {
	srv, err := Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })
	for _, name := range []string{"", "../escape", "_hidden", "with space", "a.b"} {
		require.ErrorIs(t, srv.CreateDatabase(name), ErrInvalidDatabaseName, name)
	}
	for _, name := range []string{"lab", "lab-2", "lab_2", "Lab2"} {
		require.NoError(t, srv.CreateDatabase(name), name)
	}
}

func TestDatabaseLeasePreventsDeletion(t *testing.T) {
	srv, err := Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })
	require.NoError(t, srv.CreateDatabase("leased"))
	lease, err := srv.AcquireDatabase("leased")
	require.NoError(t, err)
	require.ErrorIs(t, srv.DeleteDatabase("leased"), ErrDatabaseBusy)
	lease.Release()
	require.NoError(t, srv.DeleteDatabase("leased"))
}

func TestServerCloseContextTimesOutUntilLeaseReleased(t *testing.T) {
	srv, err := Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	lease, err := srv.AcquireDatabase(defaultDatabaseName)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, srv.CloseContext(ctx), context.DeadlineExceeded)
	lease.Release()
	require.NoError(t, srv.Close())
}

func TestConcurrentAcquireSharesOneRuntimeHandle(t *testing.T) {
	srv, err := Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })
	require.NoError(t, srv.CreateDatabase("shared"))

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

func TestAcquireRejectedAfterCloseStarts(t *testing.T) {
	srv, err := Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	lease, err := srv.AcquireDatabase(defaultDatabaseName)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	_ = srv.CloseContext(ctx)
	_, err = srv.AcquireDatabase(defaultDatabaseName)
	require.True(t, errors.Is(err, ErrServerClosed))
	lease.Release()
	require.NoError(t, srv.Close())
}
