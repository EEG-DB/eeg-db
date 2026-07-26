// Package api defines the application-service boundary consumed by EEGDB
// transports. Protocol implementations depend on these interfaces instead of
// the concrete database facade.
package api

import (
	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/quality"
)

// StudyService manages study metadata and file imports.
type StudyService interface {
	CreateStudy(study *common.Study) error
	GetStudy(studyID string) (*common.Study, error)
	ListStudies() []string
	FindStudies(attrs map[string]string) ([]*common.Study, error)
	UpdateStudy(study *common.Study) error
	DeleteStudyWithAuditDetail(studyID string, detail map[string]interface{}) error
	ImportEDFResume(jobID string) (*common.Study, error)
	ImportEDFWithSource(filePath string, attrs common.StudyAttrs, source *common.SourceFileMetadata) (*common.Study, error)
}

// SignalReadService provides typed and multi-channel signal queries.
type SignalReadService interface {
	GetChannelDataType(studyID string, channelID uint16) (uint8, error)
	QueryChannel(studyID string, channelID uint16) ([]int16, error)
	QueryChannelByIndex(studyID string, channelID uint16, startIndex, endIndex uint64) ([]int16, error)
	QueryChannelRange(studyID string, channelID uint16, startTime, endTime int64) ([]int16, error)
	QueryChannelInt24(studyID string, channelID uint16) ([]int32, error)
	QueryChannelInt24ByIndex(studyID string, channelID uint16, startIndex, endIndex uint64) ([]int32, error)
	QueryChannelInt24Range(studyID string, channelID uint16, startTime, endTime int64) ([]int32, error)
	QueryChannelFloat32ByIndex(studyID string, channelID uint16, startIndex, endIndex uint64) ([]float32, error)
	QueryChannelFloat32Range(studyID string, channelID uint16, startTime, endTime int64) ([]float32, error)
	QueryChannelFloat64ByIndex(studyID string, channelID uint16, startIndex, endIndex uint64) ([]float64, error)
	QueryChannelFloat64Range(studyID string, channelID uint16, startTime, endTime int64) ([]float64, error)
	QueryChannelInt64ByIndex(studyID string, channelID uint16, startIndex, endIndex uint64) ([]int64, error)
	QueryChannelInt64Range(studyID string, channelID uint16, startTime, endTime int64) ([]int64, error)
	QueryChannelDownsample(studyID string, channelID uint16, startIndex, endIndex uint64, factor int, method string) ([]int16, float64, error)
	QueryChannelRereferenceByIndex(studyID string, channelID uint16, referenceIDs []uint16, startIndex, endIndex uint64) ([]float64, string, error)
	QueryChannelRereferenceRange(studyID string, channelID uint16, referenceIDs []uint16, startTime, endTime int64) ([]float64, string, error)
	QueryChannelsByIndex(studyID string, channelIDs []uint16, startIndex, endIndex uint64, physical bool, referenceIDs []uint16) ([]db.ChannelQueryResult, error)
}

// SignalWriteService accepts streaming and batch signal writes.
type SignalWriteService interface {
	WriteSample(studyID string, channelID uint16, sampleIndex uint64, value int16) error
	WriteSampleBatch(studyID string, channelID uint16, sampleIndices []uint64, values []int16) (int, error)
	WriteContinuousBatch(studyID string, channelID uint16, startIndex uint64, dataType uint8, data interface{}) (int, error)
	FlushMemTable(studyID string) error
}

// EventService manages study events and derived trials.
type EventService interface {
	AppendEvents(studyID string, events []common.Event) error
	QueryEvents(studyID string, filter common.QueryEventsFilter) ([]common.Event, error)
	QueryTrials(studyID string, filter common.QueryTrialsFilter) ([]common.Trial, error)
}

// QualityService provides quality annotations, summaries, scoring, and scans.
type QualityService interface {
	AddQualityAnnotation(annotation common.QualityAnnotation) (common.QualityAnnotation, error)
	QueryQualityAnnotations(filter common.QueryQualityFilter) ([]common.QualityAnnotation, error)
	QualityScore(filter common.QueryQualityFilter) (common.QualityScore, error)
	QualitySummaries(studyID string) ([]common.QualitySummary, error)
	ScanQuality(studyID string, opts quality.DetectorOptions) (common.QualityScanReport, error)
}

// MaintenanceService provides administrative consistency and compaction tasks.
type MaintenanceService interface {
	CheckWithOptions(opts db.CheckOptions) (*db.CheckResult, error)
	CompactStudy(studyID string) error
}

// RuntimeService exposes process services needed by transport middleware and
// operational endpoints.
type RuntimeService interface {
	Auth() *auth.Service
	Audit(action, studyID string, detail map[string]interface{})
	DataDir() string
	Stats() map[string]interface{}
	StorageStats() map[string]interface{}
	MemTableStats() map[string]interface{}
}

// HTTPService is the complete application boundary used by the HTTP transport.
type HTTPService interface {
	StudyService
	SignalReadService
	SignalWriteService
	EventService
	QualityService
	MaintenanceService
	RuntimeService
}

// TCPStudyService is the metadata subset used by the TCP protocol.
type TCPStudyService interface {
	CreateStudy(study *common.Study) error
	GetStudy(studyID string) (*common.Study, error)
	ListStudies() []string
	FindStudies(attrs map[string]string) ([]*common.Study, error)
	UpdateStudy(study *common.Study) error
	DeleteStudyWithAuditDetail(studyID string, detail map[string]interface{}) error
}

// TCPEventService is the event subset used by the TCP protocol.
type TCPEventService interface {
	AppendEvents(studyID string, events []common.Event) error
	QueryEvents(studyID string, filter common.QueryEventsFilter) ([]common.Event, error)
}

// TCPSignalWriteService is the write subset used by the TCP protocol.
type TCPSignalWriteService interface {
	WriteSample(studyID string, channelID uint16, sampleIndex uint64, value int16) error
	WriteContinuousBatch(studyID string, channelID uint16, startIndex uint64, dataType uint8, data interface{}) (int, error)
	FlushMemTable(studyID string) error
}

// TCPRuntimeService is the operational subset used by TCP sessions.
type TCPRuntimeService interface {
	Auth() *auth.Service
	Audit(action, studyID string, detail map[string]interface{})
	Stats() map[string]interface{}
	StorageStats() map[string]interface{}
	MemTableStats() map[string]interface{}
}

// TCPService is the smaller application boundary used by the TCP transport.
type TCPService interface {
	TCPStudyService
	SignalReadService
	TCPSignalWriteService
	TCPEventService
	TCPRuntimeService
}

var (
	_ HTTPService = (*db.DB)(nil)
	_ TCPService  = (*db.DB)(nil)
)
