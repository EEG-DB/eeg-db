// Package application defines the use-case boundary consumed by EEGDB
// transports. Protocol implementations depend on these interfaces instead of
// the concrete database facade.
package application

import (
	"context"

	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/quality"
)

// StudyService manages study metadata and file imports.
type StudyService interface {
	CreateStudy(study *domain.Study) error
	GetStudy(studyID string) (*domain.Study, error)
	ListStudies() []string
	FindStudies(attrs map[string]string) ([]*domain.Study, error)
	UpdateStudy(study *domain.Study) error
	DeleteStudyWithAuditDetail(studyID string, detail map[string]interface{}) error
	ImportEDFResumeContext(ctx context.Context, jobID string) (*domain.Study, error)
	ImportEDFWithSourceContext(ctx context.Context, filePath string, attrs domain.StudyAttrs, source *domain.SourceFileMetadata) (*domain.Study, error)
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
	QueryChannelsByIndexContext(ctx context.Context, studyID string, channelIDs []uint16, startIndex, endIndex uint64, physical bool, referenceIDs []uint16) ([]domain.ChannelQueryResult, error)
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
	AppendEvents(studyID string, events []domain.Event) error
	QueryEvents(studyID string, filter domain.QueryEventsFilter) ([]domain.Event, error)
	QueryTrials(studyID string, filter domain.QueryTrialsFilter) ([]domain.Trial, error)
}

// QualityService provides quality annotations, summaries, scoring, and scans.
type QualityService interface {
	AddQualityAnnotation(annotation domain.QualityAnnotation) (domain.QualityAnnotation, error)
	QueryQualityAnnotations(filter domain.QueryQualityFilter) ([]domain.QualityAnnotation, error)
	QualityScore(filter domain.QueryQualityFilter) (domain.QualityScore, error)
	QualitySummaries(studyID string) ([]domain.QualitySummary, error)
	ScanQualityContext(ctx context.Context, studyID string, opts quality.DetectorOptions) (domain.QualityScanReport, error)
}

// MaintenanceService provides administrative consistency and compaction tasks.
type MaintenanceService interface {
	CheckWithOptionsContext(ctx context.Context, opts domain.CheckOptions) (*domain.CheckResult, error)
	CompactStudyContext(ctx context.Context, studyID string) error
}

// HTTPAuthService groups the authentication and token administration
// capabilities used by the HTTP transport.
type HTTPAuthService interface {
	Enabled() bool
	IssueNonce() ([]byte, error)
	ValidateProof(name string, nonce, proof []byte) (auth.TokenRecord, error)
	CreateToken(name string, role auth.Role) (string, auth.TokenRecord, error)
	ListTokens() ([]auth.TokenRecord, error)
	RevokeByID(id int64) error
}

// RuntimeService exposes operational data used by transport endpoints.
type RuntimeService interface {
	Audit(action, studyID string, detail map[string]interface{})
	DataDir() string
	Stats() map[string]interface{}
	StorageStats() map[string]interface{}
	MemTableStats() map[string]interface{}
}

// HTTPServices explicitly groups the narrow dependencies used by HTTP.
type HTTPServices struct {
	StudyService
	SignalReadService
	SignalWriteService
	EventService
	QualityService
	MaintenanceService
	RuntimeService
	AnalysisService
	AuthService HTTPAuthService
}

// TCPStudyService is the metadata subset used by the TCP protocol.
type TCPStudyService interface {
	CreateStudy(study *domain.Study) error
	GetStudy(studyID string) (*domain.Study, error)
	ListStudies() []string
	FindStudies(attrs map[string]string) ([]*domain.Study, error)
	UpdateStudy(study *domain.Study) error
	DeleteStudyWithAuditDetail(studyID string, detail map[string]interface{}) error
}

// TCPEventService is the event subset used by the TCP protocol.
type TCPEventService interface {
	AppendEvents(studyID string, events []domain.Event) error
	QueryEvents(studyID string, filter domain.QueryEventsFilter) ([]domain.Event, error)
}

// TCPSignalWriteService is the write subset used by the TCP protocol.
type TCPSignalWriteService interface {
	WriteSample(studyID string, channelID uint16, sampleIndex uint64, value int16) error
	WriteContinuousBatch(studyID string, channelID uint16, startIndex uint64, dataType uint8, data interface{}) (int, error)
	FlushMemTable(studyID string) error
}

// TCPAuthService is the proof-authentication capability used during a TCP
// handshake.
type TCPAuthService interface {
	Enabled() bool
	ValidateTCPProof(name string, nonce, proof []byte) (auth.TokenRecord, error)
}

// TCPRuntimeService is the operational subset used by TCP sessions.
type TCPRuntimeService interface {
	Audit(action, studyID string, detail map[string]interface{})
	Stats() map[string]interface{}
	StorageStats() map[string]interface{}
	MemTableStats() map[string]interface{}
}

// TCPServices explicitly groups the narrow dependencies used by TCP.
type TCPServices struct {
	TCPStudyService
	SignalReadService
	TCPSignalWriteService
	TCPEventService
	TCPRuntimeService
	AuthService TCPAuthService
}
