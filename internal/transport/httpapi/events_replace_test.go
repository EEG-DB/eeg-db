package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	db "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/EEG-DB/eeg-db/internal/bootstrap"
	dbserver "github.com/EEG-DB/eeg-db/pkg/server"
	"github.com/stretchr/testify/require"
)

func TestReplaceEventsHTTPReplacesAndClears(t *testing.T) {
	databaseServer, err := dbserver.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	server := NewHTTPServer(bootstrap.NewDatabaseServiceResolver(databaseServer), HTTPServerConfig{}, nil)

	create := httptest.NewRequest(http.MethodPost, "/api/v1/databases/default/studies", bytes.NewBufferString(`{"name":"events"}`))
	createRecorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(createRecorder, create)
	require.Equal(t, http.StatusCreated, createRecorder.Code, createRecorder.Body.String())
	var study struct {
		StudyID string `json:"study_id"`
	}
	require.NoError(t, json.Unmarshal(createRecorder.Body.Bytes(), &study))

	path := "/api/v1/databases/default/studies/" + study.StudyID + "/events"
	replace := func(payload string) {
		t.Helper()
		recorder := httptest.NewRecorder()
		server.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodPut, path, bytes.NewBufferString(payload)))
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	}
	replace(`{"events":[{"type":"marker","onset_us":10,"channel_id":65535,"code":"edited"}]}`)

	queryRecorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(queryRecorder, httptest.NewRequest(http.MethodGet, path, nil))
	require.Equal(t, http.StatusOK, queryRecorder.Code)
	require.Contains(t, queryRecorder.Body.String(), `"code":"edited"`)

	replace(`{"events":[]}`)
	queryRecorder = httptest.NewRecorder()
	server.Handler().ServeHTTP(queryRecorder, httptest.NewRequest(http.MethodGet, path, nil))
	require.Equal(t, http.StatusOK, queryRecorder.Code)
	require.Contains(t, queryRecorder.Body.String(), `"count":0`)
}
