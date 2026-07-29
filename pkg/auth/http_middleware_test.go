package auth_test

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/meta"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openTestAuthService(t *testing.T, enabled bool) *auth.Service {
	t.Helper()
	dir := t.TempDir()
	store, err := meta.NewStore(filepath.Join(dir, "meta"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	return auth.NewService(store.TokenRepository(), enabled)
}

func TestAuthMiddlewareBlocksWithoutToken(t *testing.T) {
	svc := openTestAuthService(t, true)
	plain, _, err := svc.CreateToken(context.Background(), "test", auth.RoleRead)
	require.NoError(t, err)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/studies", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := auth.HTTPMiddleware(svc, mux)

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/studies", nil))
	assert.Equal(t, http.StatusUnauthorized, rr.Code)

	nonce, err := svc.IssueNonce()
	require.NoError(t, err)
	proof := auth.ClientProof(plain, nonce)

	rr2 := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/studies", nil)
	req.Header.Set("X-EEGDB-Nonce", hex.EncodeToString(nonce))
	req.Header.Set("Authorization", fmt.Sprintf("EEGDB-Proof test:%x", proof))
	handler.ServeHTTP(rr2, req)
	assert.Equal(t, http.StatusOK, rr2.Code)

	rrBearer := httptest.NewRecorder()
	reqBearer := httptest.NewRequest(http.MethodGet, "/api/v1/studies", nil)
	reqBearer.Header.Set("Authorization", "Bearer "+plain)
	handler.ServeHTTP(rrBearer, reqBearer)
	assert.Equal(t, http.StatusUnauthorized, rrBearer.Code)

	rr3 := httptest.NewRecorder()
	handler.ServeHTTP(rr3, httptest.NewRequest(http.MethodGet, "/health", nil))
	assert.Equal(t, http.StatusOK, rr3.Code)
}

func TestAuthMiddlewareDisabled(t *testing.T) {
	svc := openTestAuthService(t, false)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/studies", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := auth.HTTPMiddleware(svc, mux)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/studies", nil))
	require.Equal(t, http.StatusOK, rr.Code)
}

func TestExplicitAdminPermissionRejectsWriter(t *testing.T) {
	svc := openTestAuthService(t, true)
	writer, _, err := svc.CreateToken(context.Background(), "writer", auth.RoleWrite)
	require.NoError(t, err)
	admin, _, err := svc.CreateToken(context.Background(), "admin", auth.RoleAdmin)
	require.NoError(t, err)
	handler := auth.HTTPMiddlewareForPermission(svc, auth.PermissionAdmin, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	request := func(name, token string) *httptest.ResponseRecorder {
		nonce, nonceErr := svc.IssueNonce()
		require.NoError(t, nonceErr)
		proof := auth.ClientProof(token, nonce)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/process/admin/logging", nil)
		req.Header.Set("X-EEGDB-Nonce", hex.EncodeToString(nonce))
		req.Header.Set("Authorization", fmt.Sprintf("EEGDB-Proof %s:%x", name, proof))
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		return rr
	}

	assert.Equal(t, http.StatusForbidden, request("writer", writer).Code)
	assert.Equal(t, http.StatusOK, request("admin", admin).Code)
}
