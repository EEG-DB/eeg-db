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

func TestHTTPSAccountLoginPermissionsAndProcessScope(t *testing.T) {
	databaseServer, err := dbserver.Open(db.Options{
		DataDir: t.TempDir(), AuthEnabled: true, AuthTokenTTL: time.Minute,
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	require.NoError(t, databaseServer.CreateDatabase("lab"))
	processAuth, err := databaseServer.ProcessAuth()
	require.NoError(t, err)
	_, err = processAuth.CreateUser(context.Background(), "process-admin", "process-admin-password", auth.RoleAdmin)
	require.NoError(t, err)
	_, err = processAuth.CreateUser(context.Background(), "process-reader", "process-reader-password", auth.RoleRead)
	require.NoError(t, err)

	lease, err := databaseServer.AcquireDatabase("default")
	require.NoError(t, err)
	defer lease.Release()
	_, err = lease.Database.Runtime().Auth().CreateUser(context.Background(), "database-admin", "database-admin-password", auth.RoleAdmin)
	require.NoError(t, err)
	disabledAdminRecord, err := lease.Database.Runtime().Auth().CreateUser(context.Background(), "disabled-admin", "disabled-admin-password", auth.RoleAdmin)
	require.NoError(t, err)

	server := NewHTTPServer(bootstrap.NewDatabaseServiceResolver(databaseServer), HTTPServerConfig{PprofEnabled: true}, nil)
	plain := httptest.NewRecorder()
	plainRequest := httptest.NewRequest(http.MethodPost, "/api/v1/process/auth/login", bytes.NewBufferString(`{"username":"process-admin","password":"process-admin-password"}`))
	server.Handler().ServeHTTP(plain, plainRequest)
	require.Equal(t, http.StatusUpgradeRequired, plain.Code)

	tlsServer := httptest.NewTLSServer(server.Handler())
	t.Cleanup(tlsServer.Close)
	processAdmin := loginTestAccount(t, tlsServer.Client(), tlsServer.URL+"/api/v1/process/auth/login", "process-admin", "process-admin-password")
	processReader := loginTestAccount(t, tlsServer.Client(), tlsServer.URL+"/api/v1/process/auth/login", "process-reader", "process-reader-password")
	databaseAdmin := loginTestAccount(t, tlsServer.Client(), tlsServer.URL+"/api/v1/databases/default/auth/login", "database-admin", "database-admin-password")
	disabledAdmin := loginTestAccount(t, tlsServer.Client(), tlsServer.URL+"/api/v1/databases/default/auth/login", "disabled-admin", "disabled-admin-password")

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

	for token, status := range map[string]int{"": http.StatusUnauthorized, processReader: http.StatusForbidden, databaseAdmin: http.StatusOK, processAdmin: http.StatusOK} {
		response := request(http.MethodGet, "/api/v1/process/admin/logging", token, nil)
		_ = response.Body.Close()
		require.Equal(t, status, response.StatusCode)
	}
	response := request(http.MethodGet, "/api/v1/process/admin/debug/pprof/goroutine?debug=1", processAdmin, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodGet, "/metrics", databaseAdmin, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodGet, "/metrics", processAdmin, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodGet, "/api/v1/databases/default/studies", processAdmin, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodGet, "/api/v1/databases/lab/studies", databaseAdmin, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodDelete, "/api/v1/databases/default/admin/users/"+jsonNumber(disabledAdminRecord.ID), processAdmin, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodGet, "/api/v1/databases/lab/studies", disabledAdmin, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusUnauthorized, response.StatusCode)

	// An administrator issued by a database can manage process accounts.
	response = request(http.MethodPost, "/api/v1/process/admin/users", databaseAdmin, bytes.NewBufferString(`{"username":"new-reader","password":"new-reader-password","role":"read"}`))
	defer response.Body.Close()
	require.Equal(t, http.StatusCreated, response.StatusCode)
	var created auth.UserRecord
	require.NoError(t, json.NewDecoder(response.Body).Decode(&created))
	require.Equal(t, "new-reader", created.Username)
	response = request(http.MethodDelete, "/api/v1/process/admin/users/"+jsonNumber(created.ID), databaseAdmin, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)

	// A process administrator can manage accounts in every database.
	response = request(http.MethodPost, "/api/v1/databases/default/admin/users", processAdmin, bytes.NewBufferString(`{"username":"database-reader","password":"database-reader-password","role":"read"}`))
	require.Equal(t, http.StatusCreated, response.StatusCode)
	var databaseReader auth.UserRecord
	require.NoError(t, json.NewDecoder(response.Body).Decode(&databaseReader))
	_ = response.Body.Close()
	databaseReaderToken := loginTestAccount(t, tlsServer.Client(), tlsServer.URL+"/api/v1/databases/default/auth/login", "database-reader", "database-reader-password")
	response = request(http.MethodDelete, "/api/v1/databases/default/admin/users/"+jsonNumber(databaseReader.ID), processAdmin, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	response = request(http.MethodGet, "/api/v1/databases/default/studies", databaseReaderToken, nil)
	_ = response.Body.Close()
	require.Equal(t, http.StatusUnauthorized, response.StatusCode)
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
