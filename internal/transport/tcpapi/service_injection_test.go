package tcpapi

import (
	"testing"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/db"
	dbserver "github.com/eegdb/eegdb/pkg/server"
	"github.com/stretchr/testify/require"
)

type tcpServiceStub struct {
	application.TCPStudyService
	application.TCPSignalReadService
	application.TCPSignalWriteService
	application.TCPEventService
	application.TCPRuntimeService
}

func TestNewTCPServerResolvesDatabaseServices(t *testing.T) {
	databaseServer, err := dbserver.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	_, err = databaseServer.CreateDatabase("lab")
	require.NoError(t, err)
	server := NewTCPServer(databaseServer, TCPServerConfig{}, nil)

	require.NotNil(t, server)
	services, lease, err := server.servicesForDatabase("lab")
	require.NoError(t, err)
	defer lease.Release()
	require.NotNil(t, services.TCPStudyService)
	require.NotNil(t, databaseServer.DatabaseByName("lab"))

	_, _, err = server.servicesForDatabase("missing")
	require.ErrorIs(t, err, dbserver.ErrDatabaseNotFound)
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
