package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/stretchr/testify/require"
)

type httpServiceStub struct {
	application.StudyService
	application.SignalReadService
	application.SignalWriteService
	application.EventService
	application.QualityService
	application.MaintenanceService
	application.RuntimeService
}

func (httpServiceStub) Auth() *auth.Service {
	return nil
}

func TestNewHTTPServerWithService(t *testing.T) {
	service := httpServiceStub{}
	server := NewHTTPServerWithService(application.HTTPServices{
		StudyService:       service,
		SignalReadService:  service,
		SignalWriteService: service,
		EventService:       service,
		QualityService:     service,
		MaintenanceService: service,
		RuntimeService:     service,
	}, HTTPServerConfig{}, nil)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/health", nil)

	server.Handler().ServeHTTP(recorder, request)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.JSONEq(t, `{"status":"ok"}`, recorder.Body.String())
}
