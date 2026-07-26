package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/stretchr/testify/require"
)

type httpServiceStub struct {
	application.StudyService
	application.ImportService
	application.SignalReadService
	application.SignalWriteService
	application.EventService
	application.QualityService
	application.MaintenanceService
	application.RuntimeService
	application.AnalysisService
}

func TestNewHTTPServerInjectsServices(t *testing.T) {
	service := httpServiceStub{}
	server := NewHTTPServer(application.HTTPServices{
		StudyService:       service,
		ImportService:      service,
		SignalReadService:  service,
		SignalWriteService: service,
		EventService:       service,
		QualityService:     service,
		MaintenanceService: service,
		RuntimeService:     service,
		AnalysisService:    service,
	}, HTTPServerConfig{}, nil)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/health", nil)

	server.Handler().ServeHTTP(recorder, request)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.JSONEq(t, `{"status":"ok"}`, recorder.Body.String())
}
