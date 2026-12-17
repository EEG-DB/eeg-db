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
