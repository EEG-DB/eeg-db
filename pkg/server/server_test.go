package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/EEG-DB/eeg-db/pkg/auth"
	db "github.com/EEG-DB/eegdb-storage/pkg/storage"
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

func TestGlobalAccountsArePersistentAcrossDatabases(t *testing.T) {
	root := t.TempDir()
	srv, err := OpenWithOptions(db.Options{DataDir: root}, ServerOptions{AuthEnabled: true})
	require.NoError(t, err)

	accountAuth, err := srv.AccountAuth()
	require.NoError(t, err)
	accountUser, err := accountAuth.CreateUser(context.Background(), "global-admin", "global-admin-password", true)
	require.NoError(t, err)

	require.NoError(t, srv.CreateDatabase("lab"))
	require.NotEqual(t, accountUser.ID, int64(0))
	require.NoError(t, srv.Close())

	reopened, err := OpenWithOptions(db.Options{DataDir: root}, ServerOptions{AuthEnabled: true})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reopened.Close()) })
	accountAuth, err = reopened.AccountAuth()
	require.NoError(t, err)
	users, err := accountAuth.ListUsers(context.Background())
	require.NoError(t, err)
	require.Len(t, users, 1)
	require.Equal(t, "global-admin", users[0].Username)

	lease, err := reopened.AcquireDatabase("lab")
	require.NoError(t, err)
	lease.Release()
}

func TestDeleteDatabaseRemovesUserPermissions(t *testing.T) {
	srv, err := OpenWithOptions(db.Options{DataDir: t.TempDir()}, ServerOptions{AuthEnabled: true})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })
	require.NoError(t, srv.CreateDatabase("lab"))
	accounts, err := srv.AccountAuth()
	require.NoError(t, err)
	user, err := accounts.CreateUser(context.Background(), "lab-reader", "lab-reader-password", false)
	require.NoError(t, err)
	require.NoError(t, accounts.SetDatabasePermission(context.Background(), user.ID, "lab", auth.RoleRead))
	token, _, err := accounts.Login(context.Background(), "lab-reader", "lab-reader-password")
	require.NoError(t, err)
	record, err := accounts.ValidateAccessTokenForDatabase(context.Background(), token, "lab")
	require.NoError(t, err)
	require.Equal(t, auth.RoleRead, record.Role)

	require.NoError(t, srv.DeleteDatabase("lab"))
	require.NoError(t, srv.CreateDatabase("lab"))
	record, err = accounts.ValidateAccessTokenForDatabase(context.Background(), token, "lab")
	require.NoError(t, err)
	require.Empty(t, record.Role)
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

func TestDeploymentRoundTrip(t *testing.T) {
	ctx := t.Context()
	s, err := Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	defer s.Close()
	require.NoError(t, s.CreateDatabase("lab"))
	ids := map[string]db.DatabaseIdentity{}
	var person string
	for _, name := range []string{"default", "lab"} {
		l, err := s.AcquireDatabase(name)
		require.NoError(t, err)
		d := l.Database
		ids[name] = d.Identity()
		require.NoError(t, d.CreateStudy(ctx, &db.Study{StudyID: "one"}))
		link, err := d.People().LinkStudy(ctx, "one", "test", db.Identifier{Issuer: "site", Value: "1"})
		require.NoError(t, err)
		person = link.PersonID
		l.Release()
	}
	backup, dest := t.TempDir(), t.TempDir()
	require.NoError(t, s.Backup(ctx, backup))
	require.NoDirExists(t, filepath.Join(backup, "accounts"))
	require.NoError(t, db.RestoreDeployment(ctx, backup, dest))
	r, err := Open(db.Options{DataDir: dest})
	require.NoError(t, err)
	defer r.Close()
	for name, id := range ids {
		l, err := r.AcquireDatabase(name)
		require.NoError(t, err)
		defer l.Release()
		require.Equal(t, id, l.Database.Identity())
		got, err := l.Database.People().LookupPerson(ctx, "one")
		require.NoError(t, err)
		require.Equal(t, person, got.PersonID)
	}
	require.NoError(t, os.WriteFile(filepath.Join(backup, "catalog", "catalog.db"), []byte("corrupt"), 0600))
	empty := t.TempDir()
	require.ErrorContains(t, db.RestoreDeployment(ctx, backup, empty), "catalog/catalog.db")
	require.NoDirExists(t, filepath.Join(empty, "databases"))
}
