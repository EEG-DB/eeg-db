package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/EEG-DB/eeg-db/pkg/accountstore"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openTestAccountService(t *testing.T, enabled bool) *auth.AccountService {
	t.Helper()
	store, err := accountstore.NewAccountStore(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	return auth.NewAccountService(store.UserRepository(), enabled, time.Minute)
}

func accessToken(t *testing.T, service *auth.AccountService, username string, role auth.Role) string {
	t.Helper()
	user, err := service.CreateUser(context.Background(), username, username+"-password", role == auth.RoleAdmin)
	require.NoError(t, err)
	if role != auth.RoleAdmin {
		require.NoError(t, service.SetDatabasePermission(context.Background(), user.ID, "test", role))
	}
	token, _, err := service.Login(context.Background(), username, username+"-password")
	require.NoError(t, err)
	return token
}

func TestAccountMiddlewareRequiresBearerAccessToken(t *testing.T) {
	service := openTestAccountService(t, true)
	token := accessToken(t, service, "reader", auth.RoleRead)
	handler := auth.HTTPMiddlewareForPermission(service.DatabaseAuthorizer("test"), auth.PermissionRead, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := auth.PrincipalFromContext(r.Context())
		require.True(t, ok)
		assert.Equal(t, "reader", principal.Username)
		w.WriteHeader(http.StatusNoContent)
	}))

	for _, header := range []string{"", "Bearer invalid"} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", header)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		assert.Equal(t, http.StatusUnauthorized, rr.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusNoContent, rr.Code)
}

func TestAccountMiddlewareEnforcesPermissions(t *testing.T) {
	service := openTestAccountService(t, true)
	writer := accessToken(t, service, "writer", auth.RoleWrite)
	admin := accessToken(t, service, "admin", auth.RoleAdmin)
	handler := auth.HTTPMiddlewareForPermission(service.DatabaseAuthorizer("test"), auth.PermissionAdmin, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	for token, expected := range map[string]int{writer: http.StatusForbidden, admin: http.StatusNoContent} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		assert.Equal(t, expected, rr.Code)
	}
}

func TestDisabledAuthBypassesMiddleware(t *testing.T) {
	service := openTestAccountService(t, false)
	handler := auth.HTTPMiddlewareForPermission(service, auth.PermissionAdmin, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.Equal(t, http.StatusNoContent, rr.Code)
}

func TestHTTPSessionActivity(t *testing.T) {
	ctx := context.Background()
	const idle = 900 * time.Millisecond
	service := newAccountService(t, idle)
	user, err := service.CreateUser(ctx, "active-user", "correct-password", false)
	require.NoError(t, err)
	require.NoError(t, service.SetDatabasePermission(ctx, user.ID, "test", auth.RoleRead))
	token, claims, err := service.Login(ctx, user.Username, "correct-password")
	require.NoError(t, err)
	expiry := func() time.Time {
		sessions, err := service.ListSessions(ctx, user.ID)
		require.NoError(t, err)
		require.Len(t, sessions, 1)
		return sessions[0].ExpiresAt
	}
	request := func(permission auth.Permission, work func()) int {
		handler := auth.HTTPMiddlewareForPermission(service.DatabaseAuthorizer("test"), permission, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if work != nil {
				work()
			}
			w.WriteHeader(http.StatusNoContent)
		}))
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		return rr.Code
	}
	first := expiry()
	require.Equal(t, http.StatusForbidden, request(auth.PermissionWrite, nil))
	require.Equal(t, first, expiry())
	// Each request starts within the idle interval, but the whole sequence
	// outlasts the initial deadline.
	for i := 0; i < 3; i++ {
		time.Sleep(idle * 2 / 5)
		require.Equal(t, http.StatusNoContent, request(auth.PermissionRead, nil))
	}
	require.True(t, time.Now().After(first))
	require.True(t, expiry().After(first))
	require.Equal(t, http.StatusNoContent, request(auth.PermissionRead, func() {
		time.Sleep(idle + idle/4)
		_, err := service.ValidateAccessToken(ctx, token)
		require.NoError(t, err)
	}))
	require.Greater(t, time.Until(expiry()), idle*3/4)
	require.Equal(t, http.StatusNoContent, request(auth.PermissionRead, func() {
		require.NoError(t, service.RevokeSession(ctx, claims.SessionID))
	}))
	require.Equal(t, http.StatusUnauthorized, request(auth.PermissionRead, nil))
}

func TestDisabledSessionIdleTimeout(t *testing.T) {
	store, err := accountstore.NewAccountStore(t.TempDir())
	require.NoError(t, err)
	defer store.Close()
	service := auth.NewAccountService(store.UserRepository(), true, 0)
	ctx := context.Background()
	user, err := service.CreateUser(ctx, "idleuser", "idleuser-password", true)
	require.NoError(t, err)
	_, claims, err := service.Login(ctx, "idleuser", "idleuser-password")
	require.NoError(t, err)
	sessions, err := service.ListSessions(ctx, user.ID)
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	require.Equal(t, 9999, sessions[0].ExpiresAt.Year())
	require.Equal(t, claims.ExpiresAt, sessions[0].ExpiresAt.Unix())
}
