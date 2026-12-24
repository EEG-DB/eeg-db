package tcpapi

import (
	"testing"

	db "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/EEG-DB/eeg-db/internal/application"
	"github.com/EEG-DB/eeg-db/internal/bootstrap"
	"github.com/EEG-DB/eeg-db/pkg/audit"
	dbserver "github.com/EEG-DB/eeg-db/pkg/server"
	"github.com/stretchr/testify/require"
)

type tcpServiceStub struct {
	application.StudyService
	application.SignalReadService
	application.TCPSignalWriteService
	application.TCPEventService
	application.RuntimeService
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
	require.NotNil(t, services.StudyService)

	_, _, err = server.servicesForDatabase("missing")
	require.ErrorIs(t, err, dbserver.ErrDatabaseNotFound)
}

func tcpTestServices() application.TCPServices {
	service := tcpServiceStub{}
	return application.TCPServices{
		StudyService:          service,
		SignalReadService:     service,
		TCPSignalWriteService: service,
		TCPEventService:       service,
		RuntimeService:        service,
	}
}
