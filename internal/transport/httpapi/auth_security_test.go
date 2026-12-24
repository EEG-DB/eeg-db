package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	db "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/EEG-DB/eeg-db/internal/bootstrap"
	"github.com/EEG-DB/eeg-db/pkg/audit"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	dbserver "github.com/EEG-DB/eeg-db/pkg/server"
	"github.com/stretchr/testify/require"
)

func TestHTTPSGlobalAccountLoginAndPermissions(t *testing.T) {
	var auditOutput bytes.Buffer
	databaseServer, err := dbserver.OpenWithOptions(db.Options{DataDir: t.TempDir()}, dbserver.ServerOptions{
		AuthEnabled: true, AuthTokenTTL: time.Minute, AuditLogger: audit.NewLogger(&auditOutput),
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	require.NoError(t, databaseServer.CreateDatabase("lab"))
	accountAuth, err := databaseServer.AccountAuth()
	require.NoError(t, err)
	_, err = accountAuth.CreateUser(context.Background(), "global-admin", "global-admin-password", true)
	require.NoError(t, err)
	reader, err := accountAuth.CreateUser(context.Background(), "global-reader", "global-reader-password", false)
	require.NoError(t, err)
	require.NoError(t, accountAuth.SetDatabasePermission(context.Background(), reader.ID, "default", auth.RoleRead))
	disabledAdminRecord, err := accountAuth.CreateUser(context.Background(), "disabled-admin", "disabled-admin-password", true)
	require.NoError(t, err)

	server := NewHTTPServer(bootstrap.NewDatabaseServiceResolver(databaseServer), HTTPServerConfig{PprofEnabled: true}, nil)
	plain := httptest.NewRecorder()
	plainRequest := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"username":"global-admin","password":"global-admin-password"}`))
	server.Handler().ServeHTTP(plain, plainRequest)
	require.Equal(t, http.StatusUpgradeRequired, plain.Code)

	tlsServer := httptest.NewTLSServer(server.Handler())
	t.Cleanup(tlsServer.Close)
	adminToken := loginTestAccount(t, tlsServer.Client(), tlsServer.URL+"/api/v1/auth/login", "global-admin", "global-admin-password")
	readerToken := loginTestAccount(t, tlsServer.Client(), tlsServer.URL+"/api/v1/auth/login", "global-reader", "global-reader-password")
	disabledAdmin := loginTestAccount(t, tlsServer.Client(), tlsServer.URL+"/api/v1/auth/login", "disabled-admin", "disabled-admin-password")

	request := func(method, path, token string, body io.Reader) *http.Response {
		t.Helper()
		req, requestErr := http.NewRequest(method, tlsServer.URL+path, body)
		require.NoError(t, requestErr)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		response, requestErr := tlsServer.Client().Do(req)
		require.NoError(t, requestErr)
		return response
	}
	for _, path := range []string{"/api/v1/databases/lab/studies", "/api/v1/databases/missing/studies"} {
		response := request(http.MethodGet, path, readerToken, nil)
		require.Equal(t, http.StatusForbidden, response.StatusCode)
		response.Body.Close()
	}
	response := request(http.MethodPost, "/api/v1/admin/users", adminToken, bytes.NewBufferString(`{"username":"oversized","password":"`+strings.Repeat("x", maxAccountRequestBodyBytes)+`"}`))
	response.Body.Close()
	require.Equal(t, http.StatusRequestEntityTooLarge, response.StatusCode)
	response = request(http.MethodPost, "/api/v1/admin/users", adminToken, bytes.NewBufferString(`{"username":"global-reader","password":"another-password"}`))
	response.Body.Close()
	require.Equal(t, http.StatusConflict, response.StatusCode)
	response = request(http.MethodPut, "/api/v1/admin/users/999999/password", adminToken, bytes.NewBufferString(`{"password":"replacement-password"}`))
	response.Body.Close()
	require.Equal(t, http.StatusNotFound, response.StatusCode)

	for token, status := range map[string]int{"": http.StatusUnauthorized, readerToken: http.StatusForbidden, adminToken: http.StatusOK} {
		response := request(http.MethodGet, "/api/v1/process/admin/logging", token, nil)
		_ = response.Body.Close()
		require.Equal(t, status, response.StatusCode)
	}
	response = request(http.MethodGet, "/api/v1/process/admin/debug/pprof/goroutine?debug=1", adminToken, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodGet, "/metrics", adminToken, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodGet, "/api/v1/databases/default/studies", readerToken, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodPut, "/api/v1/admin/users/"+jsonNumber(reader.ID)+"/permissions/missing", adminToken, bytes.NewBufferString(`{"permission":"read"}`))
	_ = response.Body.Close()
	require.Equal(t, http.StatusNotFound, response.StatusCode)
	response = request(http.MethodGet, "/api/v1/databases/lab/studies", readerToken, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusForbidden, response.StatusCode)
	response = request(http.MethodPut, "/api/v1/admin/users/"+jsonNumber(reader.ID)+"/permissions/lab", adminToken, bytes.NewBufferString(`{"permission":"write"}`))
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodGet, "/api/v1/databases/lab/studies", readerToken, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodPost, "/api/v1/databases/lab/studies", readerToken, bytes.NewBufferString(`{`))
	_ = response.Body.Close()
	require.Equal(t, http.StatusBadRequest, response.StatusCode)
	response = request(http.MethodPut, "/api/v1/admin/users/"+jsonNumber(reader.ID)+"/permissions/lab", adminToken, bytes.NewBufferString(`{"permission":"read"}`))
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodPost, "/api/v1/databases/lab/studies", readerToken, bytes.NewBufferString(`{`))
	_ = response.Body.Close()
	require.Equal(t, http.StatusForbidden, response.StatusCode)
	response = request(http.MethodDelete, "/api/v1/admin/users/"+jsonNumber(reader.ID)+"/permissions/lab", adminToken, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodGet, "/api/v1/databases/lab/studies", readerToken, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusForbidden, response.StatusCode)
	response = request(http.MethodDelete, "/api/v1/admin/users/"+jsonNumber(disabledAdminRecord.ID), adminToken, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodGet, "/api/v1/databases/lab/studies", disabledAdmin, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusUnauthorized, response.StatusCode)

	response = request(http.MethodPost, "/api/v1/admin/users", adminToken, bytes.NewBufferString(`{"username":"new-reader","password":"new-reader-password","is_admin":false}`))
	defer response.Body.Close()
	require.Equal(t, http.StatusCreated, response.StatusCode)
	var created auth.UserRecord
	require.NoError(t, json.NewDecoder(response.Body).Decode(&created))
	require.Equal(t, "new-reader", created.Username)
	require.Contains(t, auditOutput.String(), `"actor_username":"global-admin"`)
	require.Contains(t, auditOutput.String(), `"request_id":`)
	createdToken := loginTestAccount(t, tlsServer.Client(), tlsServer.URL+"/api/v1/auth/login", "new-reader", "new-reader-password")
	response = request(http.MethodGet, "/api/v1/admin/users/"+jsonNumber(created.ID)+"/sessions", adminToken, nil)
	require.Equal(t, http.StatusOK, response.StatusCode)
	var sessionPayload struct {
		Sessions []auth.SessionRecord `json:"sessions"`
	}
	require.NoError(t, json.NewDecoder(response.Body).Decode(&sessionPayload))
	response.Body.Close()
	require.NotEmpty(t, sessionPayload.Sessions)
	response = request(http.MethodDelete, "/api/v1/admin/sessions/"+sessionPayload.Sessions[0].ID, adminToken, nil)
	response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodGet, "/api/v1/databases/default/studies", createdToken, nil)
	response.Body.Close()
	require.Equal(t, http.StatusUnauthorized, response.StatusCode)
	createdToken = loginTestAccount(t, tlsServer.Client(), tlsServer.URL+"/api/v1/auth/login", "new-reader", "new-reader-password")
	response = request(http.MethodPut, "/api/v1/admin/users/"+jsonNumber(created.ID)+"/password", adminToken, bytes.NewBufferString(`{"password":"replacement-password"}`))
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodGet, "/api/v1/databases/default/studies", createdToken, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusUnauthorized, response.StatusCode)
	replacementToken := loginTestAccount(t, tlsServer.Client(), tlsServer.URL+"/api/v1/auth/login", "new-reader", "replacement-password")
	response = request(http.MethodPut, "/api/v1/account/password", replacementToken, bytes.NewBufferString(`{"current_password":"replacement-password","new_password":"final-password"}`))
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodDelete, "/api/v1/admin/users/"+jsonNumber(created.ID), adminToken, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodPost, "/api/v1/admin/users/"+jsonNumber(created.ID)+"/enable", adminToken, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	finalToken := loginTestAccount(t, tlsServer.Client(), tlsServer.URL+"/api/v1/auth/login", "new-reader", "final-password")
	response = request(http.MethodPut, "/api/v1/admin/users/"+jsonNumber(created.ID)+"/role", adminToken, bytes.NewBufferString(`{}`))
	response.Body.Close()
	require.Equal(t, http.StatusBadRequest, response.StatusCode)
	response = request(http.MethodPut, "/api/v1/admin/users/"+jsonNumber(created.ID)+"/role", adminToken, bytes.NewBufferString(`{"is_admin":true}`))
	response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodGet, "/api/v1/process/admin/logging", finalToken, nil)
	response.Body.Close()
	require.Equal(t, http.StatusUnauthorized, response.StatusCode)
	promotedToken := loginTestAccount(t, tlsServer.Client(), tlsServer.URL+"/api/v1/auth/login", "new-reader", "final-password")
	response = request(http.MethodGet, "/api/v1/process/admin/logging", promotedToken, nil)
	response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodPut, "/api/v1/admin/users/"+jsonNumber(created.ID)+"/role", adminToken, bytes.NewBufferString(`{"is_admin":false}`))
	response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	finalToken = loginTestAccount(t, tlsServer.Client(), tlsServer.URL+"/api/v1/auth/login", "new-reader", "final-password")
	response = request(http.MethodPost, "/api/v1/auth/logout", finalToken, nil)
	response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodGet, "/api/v1/databases/default/studies", finalToken, nil)
	response.Body.Close()
	require.Equal(t, http.StatusUnauthorized, response.StatusCode)

	response = request(http.MethodPost, "/api/v1/databases/default/auth/login", "", bytes.NewBufferString(`{"username":"global-admin","password":"global-admin-password"}`))
	_ = response.Body.Close()
	require.Equal(t, http.StatusNotFound, response.StatusCode)
}

func TestAccountManagementUnavailableWhenAuthenticationDisabled(t *testing.T) {
	databaseServer, err := dbserver.OpenWithOptions(db.Options{DataDir: t.TempDir()}, dbserver.ServerOptions{AuthEnabled: false})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	server := NewHTTPServer(bootstrap.NewDatabaseServiceResolver(databaseServer), HTTPServerConfig{PprofEnabled: true}, nil)
	tlsServer := httptest.NewTLSServer(server.Handler())
	t.Cleanup(tlsServer.Close)

	for _, request := range []*http.Request{
		mustRequest(t, http.MethodGet, tlsServer.URL+"/api/v1/admin/users", nil),
		mustRequest(t, http.MethodPost, tlsServer.URL+"/api/v1/admin/users", bytes.NewBufferString(`{"username":"planted-admin","password":"planted-password","is_admin":true}`)),
		mustRequest(t, http.MethodPost, tlsServer.URL+"/api/v1/auth/login", bytes.NewBufferString(`{"username":"admin","password":"password"}`)),
		mustRequest(t, http.MethodGet, tlsServer.URL+"/metrics", nil),
		mustRequest(t, http.MethodGet, tlsServer.URL+"/api/v1/process/admin/logging", nil),
		mustRequest(t, http.MethodGet, tlsServer.URL+"/api/v1/process/admin/debug/pprof/goroutine", nil),
	} {
		request.Header.Set("Content-Type", "application/json")
		response, err := tlsServer.Client().Do(request)
		require.NoError(t, err)
		require.Equal(t, http.StatusServiceUnavailable, response.StatusCode)
		response.Body.Close()
	}
	accountAuth, err := databaseServer.AccountAuth()
	require.NoError(t, err)
	users, err := accountAuth.ListUsers(context.Background())
	require.NoError(t, err)
	require.Empty(t, users)
}

func mustRequest(t *testing.T, method, url string, body io.Reader) *http.Request {
	t.Helper()
	request, err := http.NewRequest(method, url, body)
	require.NoError(t, err)
	return request
}

func loginTestAccount(t *testing.T, client *http.Client, url, username, password string) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{"username": username, "password": password})
	require.NoError(t, err)
	response, err := client.Post(url, "application/json", bytes.NewReader(body))
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	var payload struct {
		AccessToken string `json:"access_token"`
	}
	require.NoError(t, json.NewDecoder(response.Body).Decode(&payload))
	require.NotEmpty(t, payload.AccessToken)
	return payload.AccessToken
}

func jsonNumber(value int64) string {
	data, _ := json.Marshal(value)
	return string(data)
}
