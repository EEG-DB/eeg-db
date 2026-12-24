package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	db "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/EEG-DB/eeg-db/internal/bootstrap"
	dbserver "github.com/EEG-DB/eeg-db/pkg/server"
	"github.com/stretchr/testify/require"
)

func TestQualityAnnotationUpdateAndDeleteHTTP(t *testing.T) {
	databaseServer, err := dbserver.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	server := NewHTTPServer(bootstrap.NewDatabaseServiceResolver(databaseServer), HTTPServerConfig{}, nil)

	createRecorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(createRecorder, httptest.NewRequest(http.MethodPost, "/api/v1/databases/default/studies", bytes.NewBufferString(`{"name":"quality"}`)))
	var study struct {
		StudyID string `json:"study_id"`
	}
	require.NoError(t, json.Unmarshal(createRecorder.Body.Bytes(), &study))
	base := "/api/v1/databases/default/studies/" + study.StudyID + "/quality"

	addRecorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(addRecorder, httptest.NewRequest(http.MethodPost, base, bytes.NewBufferString(`{"start_index":1,"end_index":2,"type":"spike","severity":"bad","confidence":1,"source":"manual"}`)))
	require.Equal(t, http.StatusCreated, addRecorder.Code, addRecorder.Body.String())
	var annotation struct {
		ID int64 `json:"id"`
	}
	require.NoError(t, json.Unmarshal(addRecorder.Body.Bytes(), &annotation))

	itemPath := fmt.Sprintf("%s/%d", base, annotation.ID)
	updateRecorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(updateRecorder, httptest.NewRequest(http.MethodPatch, itemPath, bytes.NewBufferString(`{"start_index":1,"end_index":2,"type":"spike","severity":"warning","confidence":1,"source":"manual","review_note":"false positive"}`)))
	require.Equal(t, http.StatusOK, updateRecorder.Code, updateRecorder.Body.String())
	require.Contains(t, updateRecorder.Body.String(), `"severity":"warning"`)

	deleteRecorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(deleteRecorder, httptest.NewRequest(http.MethodDelete, itemPath, nil))
	require.Equal(t, http.StatusOK, deleteRecorder.Code, deleteRecorder.Body.String())
}
