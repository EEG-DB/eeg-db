package tcpapi

import (
	"testing"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/stretchr/testify/require"
)

type tcpServiceStub struct {
	application.TCPStudyService
	application.SignalReadService
	application.TCPSignalWriteService
	application.TCPEventService
	application.TCPRuntimeService
}

func TestNewTCPServerWithService(t *testing.T) {
	services := tcpTestServices()
	server := NewTCPServerWithService(services, TCPServerConfig{}, nil)

	require.NotNil(t, server)
	require.Equal(t, services, server.services)
}

func tcpTestServices() application.TCPServices {
	service := tcpServiceStub{}
	return application.TCPServices{
		TCPStudyService:       service,
		SignalReadService:     service,
		TCPSignalWriteService: service,
		TCPEventService:       service,
		TCPRuntimeService:     service,
	}
}
