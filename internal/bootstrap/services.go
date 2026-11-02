package bootstrap

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/maintenance"
	"github.com/eegdb/eegdb-storage/pkg/quality"
	"github.com/eegdb/eegdb/pkg/server"
)

// DatabaseServiceResolver composes and owns per-database application services.
type DatabaseServiceResolver struct {
	databases     *server.Server
	mu            sync.RWMutex
	adminJobs     map[string]*application.AdminJobService
	stopLifecycle func()
	closed        bool
}

func NewDatabaseServiceResolver(databases *server.Server) *DatabaseServiceResolver {
	r := &DatabaseServiceResolver{
		databases: databases,
		adminJobs: make(map[string]*application.AdminJobService),
	}
	r.stopLifecycle = databases.SubscribeDatabaseLifecycle(r.handleDatabaseLifecycle)
	return r
}

func (r *DatabaseServiceResolver) AcquireHTTP(databaseID string) (application.HTTPServiceLease, error) {
	// 先持有数据库租约，再构造请求所需服务；任何后续失败都必须释放租约。
	lease, err := r.databases.AcquireDatabase(databaseID)
	if err != nil {
		return application.HTTPServiceLease{}, err
	}
	jobs, err := r.adminJobsForDatabase(databaseID)
	if err != nil {
		lease.Release()
		return application.HTTPServiceLease{}, err
	}
	services := HTTPServices(lease.Database)
	accountAuth, err := r.databases.AccountAuth()
	if err != nil {
		lease.Release()
		return application.HTTPServiceLease{}, err
	}
	services.AuthService = accountAuth.DatabaseAuthorizer(databaseID)
	return application.HTTPServiceLease{
		Services:  services,
		AdminJobs: jobs,
		Release:   lease.Release,
	}, nil
}

func (r *DatabaseServiceResolver) AcquireTCP(databaseID string) (application.TCPServiceLease, error) {
	lease, err := r.databases.AcquireDatabase(databaseID)
	if err != nil {
		return application.TCPServiceLease{}, err
	}
	services := TCPServices(lease.Database)
	accountAuth, err := r.databases.AccountAuth()
	if err != nil {
		lease.Release()
		return application.TCPServiceLease{}, err
	}
	services.AuthService = accountAuth.DatabaseAuthorizer(databaseID)
	return application.TCPServiceLease{
		Services: services,
		Release:  lease.Release,
	}, nil
}

func (r *DatabaseServiceResolver) AcquireProcess() (application.ProcessServiceLease, error) {
	accountAuth, err := r.databases.AccountAuth()
	if err != nil {
		return application.ProcessServiceLease{}, err
	}
	return application.ProcessServiceLease{
		Services: application.ProcessServices{AuthService: accountAuth},
		Release:  func() {},
	}, nil
}

func (r *DatabaseServiceResolver) DatabaseAuth(databaseID string) (application.AccessTokenValidator, error) {
	accountAuth, err := r.databases.AccountAuth()
	if err != nil {
		return nil, err
	}
	return accountAuth.DatabaseAuthorizer(databaseID), nil
}

func (r *DatabaseServiceResolver) ListDatabases() ([]string, error) {
	return r.databases.ListDatabases()
}

// Close cancels and drains all asynchronous application jobs.
func (r *DatabaseServiceResolver) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return r.CloseContext(ctx)
}

func (r *DatabaseServiceResolver) CloseContext(ctx context.Context) error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	stopLifecycle := r.stopLifecycle
	r.stopLifecycle = nil
	jobsByDatabase := r.adminJobs
	r.adminJobs = make(map[string]*application.AdminJobService)
	r.mu.Unlock()
	if stopLifecycle != nil {
		stopLifecycle()
	}
	var closeErr error
	for _, jobs := range jobsByDatabase {
		closeErr = errors.Join(closeErr, jobs.CloseContext(ctx))
	}
	return closeErr
}

func (r *DatabaseServiceResolver) handleDatabaseLifecycle(event server.DatabaseLifecycleEvent) {
	if event.Type != server.DatabaseDeleted {
		return
	}
	r.mu.Lock()
	jobs := r.adminJobs[event.Name]
	delete(r.adminJobs, event.Name)
	r.mu.Unlock()
	if jobs != nil {
		jobs.Close()
	}
}

func (r *DatabaseServiceResolver) adminJobsForDatabase(databaseID string) (*application.AdminJobService, error) {
	r.mu.RLock()
	jobs := r.adminJobs[databaseID]
	closed := r.closed
	r.mu.RUnlock()
	if closed {
		return nil, errors.New("database service resolver is closed")
	}
	if jobs != nil {
		return jobs, nil
	}

	// 后台任务不能复用 HTTP 请求租约：请求结束后任务仍可能运行，因此每次执行时
	// 由 databaseAdminOperations 重新获取一个独立租约。
	jobs = application.NewAdminJobService(&databaseAdminOperations{
		databases:  r.databases,
		databaseID: databaseID,
	})
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		jobs.Close()
		return nil, errors.New("database service resolver is closed")
	}
	if existing := r.adminJobs[databaseID]; existing != nil {
		jobs.Close()
		return existing, nil
	}
	r.adminJobs[databaseID] = jobs
	return jobs, nil
}

// databaseAdminOperations acquires a fresh database lease for each background
// job, independently of any transport request lifetime.
type databaseAdminOperations struct {
	databases  *server.Server
	databaseID string
}

func (o *databaseAdminOperations) CheckWithOptions(ctx context.Context, opts maintenance.CheckOptions) (*maintenance.CheckResult, error) {
	lease, err := o.databases.AcquireDatabase(o.databaseID)
	if err != nil {
		return nil, err
	}
	defer lease.Release()
	return lease.Database.Maintenance().CheckWithOptions(ctx, opts)
}

func (o *databaseAdminOperations) ScanQuality(ctx context.Context, studyID string, opts quality.DetectorOptions) (domain.QualityScanReport, error) {
	lease, err := o.databases.AcquireDatabase(o.databaseID)
	if err != nil {
		return domain.QualityScanReport{}, err
	}
	defer lease.Release()
	return application.NewQualityService(lease.Database, lease.Database.Quality()).ScanQuality(ctx, studyID, opts)
}
