package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/eegdb/eegdb/internal/bootstrap"
	"github.com/eegdb/eegdb/pkg/db"
	dbserver "github.com/eegdb/eegdb/pkg/server"
	"github.com/stretchr/testify/require"
)

func TestNewHTTPServerUsesDatabaseServer(t *testing.T) {
	databaseServer, err := dbserver.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	server := NewHTTPServer(bootstrap.NewDatabaseServiceResolver(databaseServer), HTTPServerConfig{}, nil)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/health", nil)

	server.Handler().ServeHTTP(recorder, request)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.JSONEq(t, `{"status":"ok"}`, recorder.Body.String())
}

func TestDatabaseRoutesKeepStudiesIsolated(t *testing.T) {
	databaseServer, err := dbserver.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	require.NoError(t, databaseServer.CreateDatabase("alpha"))
	require.NoError(t, databaseServer.CreateDatabase("beta"))
	server := NewHTTPServer(bootstrap.NewDatabaseServiceResolver(databaseServer), HTTPServerConfig{}, nil)

	body := bytes.NewBufferString(`{"name":"Alpha"}`)
	create := httptest.NewRequest(http.MethodPost, "/api/v1/databases/alpha/studies", body)
	create.Header.Set("Content-Type", "application/json")
	createRecorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(createRecorder, create)
	require.Equal(t, http.StatusCreated, createRecorder.Code, createRecorder.Body.String())
	var created struct {
		StudyID string `json:"study_id"`
	}
	require.NoError(t, json.Unmarshal(createRecorder.Body.Bytes(), &created))
	require.NotEmpty(t, created.StudyID)

	list := func(databaseID string) []string {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, "/api/v1/databases/"+databaseID+"/studies", nil)
		recorder := httptest.NewRecorder()
		server.Handler().ServeHTTP(recorder, request)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		var response struct {
			StudyIDs []string `json:"study_ids"`
		}
		require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
		return response.StudyIDs
	}

	require.Equal(t, []string{created.StudyID}, list("alpha"))
	require.Empty(t, list("beta"))

	metrics := httptest.NewRecorder()
	server.Handler().ServeHTTP(metrics, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	require.Equal(t, http.StatusOK, metrics.Code, metrics.Body.String())
	require.Contains(t, metrics.Body.String(), `eegdb_studies_total{database_id="alpha"} 1`)
	require.Contains(t, metrics.Body.String(), `eegdb_studies_total{database_id="beta"} 0`)
	require.Contains(t, metrics.Body.String(), `eegdb_studies_total{database_id="default"} 0`)

	missing := httptest.NewRequest(http.MethodGet, "/api/v1/databases/missing/studies", nil)
	missingRecorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(missingRecorder, missing)
	require.Equal(t, http.StatusNotFound, missingRecorder.Code)

	databaseNames, err := databaseServer.ListDatabases()
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"alpha", "beta", "default"}, databaseNames)
}
