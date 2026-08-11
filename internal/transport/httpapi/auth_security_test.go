package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/eegdb/eegdb/internal/bootstrap"
	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/db"
	dbserver "github.com/eegdb/eegdb/pkg/server"
	"github.com/stretchr/testify/require"
)

func TestHTTPSGlobalAccountLoginAndPermissions(t *testing.T) {
	databaseServer, err := dbserver.Open(db.Options{
		DataDir: t.TempDir(), AuthEnabled: true, AuthTokenTTL: time.Minute,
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

	for token, status := range map[string]int{"": http.StatusUnauthorized, readerToken: http.StatusForbidden, adminToken: http.StatusOK} {
		response := request(http.MethodGet, "/api/v1/process/admin/logging", token, nil)
		_ = response.Body.Close()
		require.Equal(t, status, response.StatusCode)
	}
	response := request(http.MethodGet, "/api/v1/process/admin/debug/pprof/goroutine?debug=1", adminToken, nil)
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
	response = request(http.MethodDelete, "/api/v1/admin/users/"+jsonNumber(created.ID), adminToken, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)

	response = request(http.MethodPost, "/api/v1/databases/default/auth/login", "", bytes.NewBufferString(`{"username":"global-admin","password":"global-admin-password"}`))
	_ = response.Body.Close()
	require.Equal(t, http.StatusNotFound, response.StatusCode)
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
