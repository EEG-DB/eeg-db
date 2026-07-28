// Package application defines the use-case boundaries consumed by EEGDB
// transports. Protocol implementations depend on these contracts instead of
// the concrete database facade.
package application

// HTTPServices groups the capabilities used by the HTTP transport.
type HTTPServices struct {
	StudyService
	FileTransferService
	SignalReadService
	SignalWriteService
	EventService
	QualityService
	MaintenanceService
	RuntimeService
	AnalysisService
	AuthService HTTPAuthService
}

// TCPServices groups only the capabilities used by the TCP transport.
type TCPServices struct {
	TCPStudyService
	TCPSignalReadService
	TCPSignalWriteService
	TCPEventService
	TCPRuntimeService
	AuthService TCPAuthService
}
