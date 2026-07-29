// Package application defines the use-case boundaries consumed by EEGDB
// transports. Protocol implementations depend on these contracts instead of
// the concrete database facade.
package application

// HTTPServices groups the capabilities used by the HTTP transport.
type HTTPServices struct {
	StudyService
	FileTransferService
	SignalQueryService
	MultiSignalQueryService
	SignalWriteService
	EventService
	QualityService
	MaintenanceService
	RuntimeService
	AnalysisService
	ChannelExportService
	AuthService HTTPAuthService
}

// TCPServices groups only the capabilities used by the TCP transport.
type TCPServices struct {
	TCPStudyService
	TCPSignalReadService
	SignalQueryService
	TCPSignalWriteService
	TCPEventService
	TCPRuntimeService
	AuthService TCPAuthService
}

// HTTPServiceLease pins one database while its HTTP services are in use.
type HTTPServiceLease struct {
	Services HTTPServices
	Release  func()
}

// TCPServiceLease pins one database while its TCP services are in use.
type TCPServiceLease struct {
	Services TCPServices
	Release  func()
}

// ProcessServices contains capabilities guarded by process-administrator
// credentials rather than a tenant database's authorization scope.
type ProcessServices struct {
	AuthService HTTPAuthService
}

type ProcessServiceLease struct {
	Services ProcessServices
	Release  func()
}

type DatabaseLifecycleEventType string

const (
	DatabaseLifecycleCreated DatabaseLifecycleEventType = "created"
	DatabaseLifecycleDeleted DatabaseLifecycleEventType = "deleted"
)

type DatabaseLifecycleEvent struct {
	Type       DatabaseLifecycleEventType
	DatabaseID string
}

type DatabaseLifecycleSource interface {
	SubscribeDatabaseLifecycle(listener func(DatabaseLifecycleEvent)) func()
}

// DatabaseServiceResolver selects per-database application services without
// exposing database implementation or composition details to transports.
type DatabaseServiceResolver interface {
	AcquireHTTP(databaseID string) (HTTPServiceLease, error)
	AcquireTCP(databaseID string) (TCPServiceLease, error)
	AcquireProcess() (ProcessServiceLease, error)
	ListDatabases() ([]string, error)
}
