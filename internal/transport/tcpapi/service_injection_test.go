package tcpapi

import (
	"testing"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/stretchr/testify/require"
)

type tcpServiceStub struct {
	application.TCPStudyService
	application.TCPSignalReadService
	application.TCPSignalWriteService
	application.TCPEventService
	application.TCPRuntimeService
}

func TestNewTCPServerInjectsServices(t *testing.T) {
	services := tcpTestServices()
	server := NewTCPServer(services, TCPServerConfig{}, nil)

	require.NotNil(t, server)
	require.Equal(t, services, server.services)
}

func tcpTestServices() application.TCPServices {
	service := tcpServiceStub{}
	return application.TCPServices{
		TCPStudyService:       service,
		TCPSignalReadService:  service,
		TCPSignalWriteService: service,
		TCPEventService:       service,
		TCPRuntimeService:     service,
	}
}
