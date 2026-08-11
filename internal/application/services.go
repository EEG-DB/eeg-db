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
	AuthService     HTTPAuthService
	GlobalAdminAuth AccessTokenValidator
}

// CommandServices groups the application use cases used by one-shot CLI
// commands. CLI adapters never depend on database implementation methods.
type CommandServices struct {
	StudyMetadataReader
	EDFImportService
	SignalQueryService
}

// TCPServices groups only the capabilities used by the TCP transport.
type TCPServices struct {
	StudyService
	SignalReadService
	SignalQueryService
	TCPSignalWriteService
	TCPEventService
	RuntimeService
	AuthService     TCPAuthService
	GlobalAdminAuth AccessTokenValidator
}

// HTTPServiceLease pins one database while its HTTP services are in use.
type HTTPServiceLease struct {
	Services  HTTPServices
	AdminJobs AdminJobController
	Release   func()
}

// TCPServiceLease pins one database while its TCP services are in use.
type TCPServiceLease struct {
	Services TCPServices
	Release  func()
}

// ProcessServices contains process accounts plus the validator that accepts a
// verified administrator issued by any account scope.
type ProcessServices struct {
	AuthService     HTTPAuthService
	GlobalAdminAuth AccessTokenValidator
}

type ProcessServiceLease struct {
	Services ProcessServices
	Release  func()
}

// DatabaseServiceResolver selects per-database application services without
// exposing database implementation or composition details to transports.
type DatabaseServiceResolver interface {
	AcquireHTTP(databaseID string) (HTTPServiceLease, error)
	AcquireTCP(databaseID string) (TCPServiceLease, error)
	AcquireProcess() (ProcessServiceLease, error)
	ListDatabases() ([]string, error)
}
