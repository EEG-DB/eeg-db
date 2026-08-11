package auth_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/meta"
	"github.com/stretchr/testify/require"
)

func newAccountService(t *testing.T, databaseID string, ttl time.Duration) *auth.AccountService {
	t.Helper()
	store, err := meta.NewStore(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	return auth.NewAccountService(store.UserRepository(), true, databaseID, ttl)
}

func TestAccountLoginExpiryDisableAndDatabaseBinding(t *testing.T) {
	ctx := context.Background()
	store, err := meta.NewStore(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	service := auth.NewAccountService(store.UserRepository(), true, "lab-a", time.Minute)
	user, err := service.CreateUser(ctx, "lab-user", "correct-password", auth.RoleWrite)
	require.NoError(t, err)

	token, claims, err := service.Login(ctx, "lab-user", "correct-password")
	require.NoError(t, err)
	require.Equal(t, "lab-a", claims.DatabaseID)
	scope, err := auth.AccessTokenScope(token)
	require.NoError(t, err)
	require.Equal(t, "lab-a", scope)
	_, err = auth.AccessTokenScope("malformed")
	require.Error(t, err)
	_, _, err = service.Login(ctx, "lab-user", "wrong-password")
	require.Error(t, err)

	other := auth.NewAccountService(store.UserRepository(), true, "lab-b", time.Minute)
	_, err = other.ValidateAccessToken(ctx, token)
	require.ErrorContains(t, err, "invalid or expired")

	require.NoError(t, service.DisableUser(ctx, user.ID))
	_, err = service.ValidateAccessToken(ctx, token)
	require.ErrorContains(t, err, "invalid or expired")
	_, _, err = service.Login(ctx, "lab-user", "correct-password")
	require.Error(t, err)
}

func TestExpiredAccessTokenIsRejected(t *testing.T) {
	ctx := context.Background()
	service := newAccountService(t, "lab", time.Second)
	_, err := service.CreateUser(ctx, "short-lived", "correct-password", auth.RoleRead)
	require.NoError(t, err)
	token, _, err := service.Login(ctx, "short-lived", "correct-password")
	require.NoError(t, err)
	time.Sleep(1100 * time.Millisecond)
	_, err = service.ValidateAccessToken(ctx, token)
	require.ErrorContains(t, err, "invalid or expired")
}

func TestCannotDisableLastAdministrator(t *testing.T) {
	ctx := context.Background()
	service := newAccountService(t, "lab", time.Minute)
	first, err := service.CreateUser(ctx, "first-admin", "correct-password", auth.RoleAdmin)
	require.NoError(t, err)
	require.ErrorContains(t, service.DisableUser(ctx, first.ID), "last administrator")
	_, err = service.CreateUser(ctx, "second-admin", "correct-password", auth.RoleAdmin)
	require.NoError(t, err)
	require.NoError(t, service.DisableUser(ctx, first.ID))
}

func TestConcurrentDisablePreservesAnAdministrator(t *testing.T) {
	ctx := context.Background()
	service := newAccountService(t, "lab", time.Minute)
	first, err := service.CreateUser(ctx, "first-admin", "correct-password", auth.RoleAdmin)
	require.NoError(t, err)
	second, err := service.CreateUser(ctx, "second-admin", "correct-password", auth.RoleAdmin)
	require.NoError(t, err)

	var wait sync.WaitGroup
	wait.Add(2)
	for _, id := range []int64{first.ID, second.ID} {
		go func() {
			defer wait.Done()
			_ = service.DisableUser(ctx, id)
		}()
	}
	wait.Wait()
	admins, err := service.ActiveAdminCount(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, admins)
}
