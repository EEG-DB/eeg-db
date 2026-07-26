package tcpapi

import (
	"testing"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/stretchr/testify/require"
)

type tcpServiceStub struct {
	application.TCPService
}

func TestNewTCPServerWithService(t *testing.T) {
	service := tcpServiceStub{}
	server := NewTCPServerWithService(service, TCPServerConfig{}, nil)

	require.NotNil(t, server)
	require.Equal(t, service, server.database)
}
