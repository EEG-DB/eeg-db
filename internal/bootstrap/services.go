package bootstrap

import (
	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/server"
)

// DatabaseServiceResolver composes application services for leased databases.
type DatabaseServiceResolver struct {
	databases *server.Server
}

func NewDatabaseServiceResolver(databases *server.Server) *DatabaseServiceResolver {
	return &DatabaseServiceResolver{databases: databases}
}

func (r *DatabaseServiceResolver) AcquireHTTP(databaseID string) (application.HTTPServiceLease, error) {
	lease, err := r.databases.AcquireDatabase(databaseID)
	if err != nil {
		return application.HTTPServiceLease{}, err
	}
	return application.HTTPServiceLease{
		Services: HTTPServices(lease.Database),
		Release:  lease.Release,
	}, nil
}

func (r *DatabaseServiceResolver) AcquireTCP(databaseID string) (application.TCPServiceLease, error) {
	lease, err := r.databases.AcquireDatabase(databaseID)
	if err != nil {
		return application.TCPServiceLease{}, err
	}
	return application.TCPServiceLease{
		Services: TCPServices(lease.Database),
		Release:  lease.Release,
	}, nil
}

func (r *DatabaseServiceResolver) AcquireProcess() (application.ProcessServiceLease, error) {
	lease, err := r.databases.AcquireDefaultDatabase()
	if err != nil {
		return application.ProcessServiceLease{}, err
	}
	return application.ProcessServiceLease{
		Services: application.ProcessServices{AuthService: lease.Database.Runtime().Auth()},
		Release:  lease.Release,
	}, nil
}

func (r *DatabaseServiceResolver) ListDatabases() ([]string, error) {
	return r.databases.ListDatabases()
}

func (r *DatabaseServiceResolver) SubscribeDatabaseLifecycle(listener func(application.DatabaseLifecycleEvent)) func() {
	return r.databases.SubscribeDatabaseLifecycle(func(event server.DatabaseLifecycleEvent) {
		listener(application.DatabaseLifecycleEvent{
			Type:       application.DatabaseLifecycleEventType(event.Type),
			DatabaseID: event.Name,
		})
	})
}
