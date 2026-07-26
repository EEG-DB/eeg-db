package db

import "github.com/eegdb/eegdb/internal/application"

// StudyService groups study catalog, import, event, trial, and quality use cases.
// Embedded interfaces intentionally restrict the method set exposed by this
// service even though DB remains the compatibility implementation underneath.
type StudyService struct {
	application.StudyService
	application.EventService
	application.QualityService
}

// SignalService groups typed signal reads and streaming/batch writes.
type SignalService struct {
	application.SignalReadService
	application.SignalWriteService
}

// MaintenanceService groups integrity checks and compaction.
type MaintenanceService struct {
	application.MaintenanceService
}

// RuntimeService groups auth, audit, statistics, and process metadata.
type RuntimeService struct {
	application.RuntimeService
}

// Services is the application service composition consumed by transports.
type Services struct {
	*StudyService
	*SignalService
	*MaintenanceService
	*RuntimeService
}

// NewServices builds narrow application services over a DB compatibility facade.
func NewServices(database *DB) *Services {
	return &Services{
		StudyService: &StudyService{
			StudyService:   database,
			EventService:   database,
			QualityService: database,
		},
		SignalService: &SignalService{
			SignalReadService:  database,
			SignalWriteService: database,
		},
		MaintenanceService: &MaintenanceService{MaintenanceService: database},
		RuntimeService:     &RuntimeService{RuntimeService: database},
	}
}
