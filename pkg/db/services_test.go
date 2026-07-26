package db

import (
	"testing"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/stretchr/testify/require"
)

func TestNewServicesComposesApplicationBoundaries(t *testing.T) {
	database := openTestDB(t)
	services := NewServices(database)

	require.NotNil(t, services.StudyService)
	require.NotNil(t, services.SignalService)
	require.NotNil(t, services.MaintenanceService)
	require.NotNil(t, services.RuntimeService)

	var httpService application.HTTPService = services
	var tcpService application.TCPService = services
	require.Same(t, services, httpService)
	require.Same(t, services, tcpService)
}
