package tcpapi

import (
	"testing"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/internal/bootstrap"
	"github.com/eegdb/eegdb/pkg/audit"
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

func (tcpServiceStub) Audit(audit.Event) {}

func TestNewTCPServerResolvesDatabaseServices(t *testing.T) {
	databaseServer, err := dbserver.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	require.NoError(t, databaseServer.CreateDatabase("lab"))
	server := NewTCPServer(bootstrap.NewDatabaseServiceResolver(databaseServer), TCPServerConfig{}, nil)

	require.NotNil(t, server)
	services, release, err := server.servicesForDatabase("lab")
	require.NoError(t, err)
	defer release()
	require.NotNil(t, services.TCPStudyService)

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
