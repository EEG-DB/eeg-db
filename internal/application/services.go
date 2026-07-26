// Package application defines the use-case boundary consumed by EEGDB
// transports. Protocol implementations depend on these interfaces instead of
// the concrete database facade.
package application

import (
	"context"

	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/maintenance"
	"github.com/eegdb/eegdb/pkg/quality"
	"github.com/eegdb/eegdb/pkg/query"
)

// StudyService manages study metadata and file imports.
type StudyService interface {
	CreateStudy(ctx context.Context, study *domain.Study) error
	GetStudy(ctx context.Context, studyID string) (*domain.Study, error)
	ListStudies(ctx context.Context) []string
	FindStudies(ctx context.Context, attrs map[string]string) ([]*domain.Study, error)
	UpdateStudy(ctx context.Context, study *domain.Study) error
	DeleteStudyWithAuditDetail(ctx context.Context, studyID string, detail map[string]interface{}) error
	ImportEDFResume(ctx context.Context, jobID string) (*domain.Study, error)
	ImportEDFWithSource(ctx context.Context, filePath string, attrs domain.StudyAttrs, source *domain.SourceFileMetadata) (*domain.Study, error)
}

// SignalReadService provides typed and multi-channel signal queries.
type SignalReadService interface {
	GetChannelDataType(ctx context.Context, studyID string, channelID uint16) (uint8, error)
	QueryChannel(ctx context.Context, studyID string, channelID uint16) ([]int16, error)
	QueryChannelByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int16, error)
	QueryChannelRange(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]int16, error)
	QueryChannelInt24(ctx context.Context, studyID string, channelID uint16) ([]int32, error)
	QueryChannelInt24ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int32, error)
	QueryChannelInt24Range(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]int32, error)
	QueryChannelFloat32ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float32, error)
	QueryChannelFloat32Range(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]float32, error)
	QueryChannelFloat64ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float64, error)
	QueryChannelFloat64Range(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]float64, error)
	QueryChannelInt64ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int64, error)
	QueryChannelInt64Range(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]int64, error)
	QueryChannelDownsample(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64, factor int, method string) ([]int16, float64, error)
	QueryChannelRereferenceByIndex(ctx context.Context, studyID string, channelID uint16, referenceIDs []uint16, startIndex, endIndex uint64) ([]float64, string, error)
	QueryChannelRereferenceRange(ctx context.Context, studyID string, channelID uint16, referenceIDs []uint16, startTime, endTime int64) ([]float64, string, error)
	QueryChannelsByIndex(ctx context.Context, studyID string, channelIDs []uint16, startIndex, endIndex uint64, physical bool, referenceIDs []uint16) ([]query.ChannelResult, error)
}

// SignalWriteService accepts streaming and batch signal writes.
type SignalWriteService interface {
	WriteSample(ctx context.Context, studyID string, channelID uint16, sampleIndex uint64, value int16) error
	WriteSampleBatch(ctx context.Context, studyID string, channelID uint16, sampleIndices []uint64, values []int16) (int, error)
	WriteContinuousBatch(ctx context.Context, studyID string, channelID uint16, startIndex uint64, dataType uint8, data interface{}) (int, error)
	FlushMemTable(ctx context.Context, studyID string) error
}

// EventService manages study events and derived trials.
type EventService interface {
	AppendEvents(ctx context.Context, studyID string, events []domain.Event) error
	QueryEvents(ctx context.Context, studyID string, filter domain.QueryEventsFilter) ([]domain.Event, error)
	QueryTrials(ctx context.Context, studyID string, filter domain.QueryTrialsFilter) ([]domain.Trial, error)
}

// QualityService provides quality annotations, summaries, scoring, and scans.
type QualityService interface {
	AddQualityAnnotation(ctx context.Context, annotation domain.QualityAnnotation) (domain.QualityAnnotation, error)
	QueryQualityAnnotations(ctx context.Context, filter domain.QueryQualityFilter) ([]domain.QualityAnnotation, error)
	QualityScore(ctx context.Context, filter domain.QueryQualityFilter) (domain.QualityScore, error)
	QualitySummaries(ctx context.Context, studyID string) ([]domain.QualitySummary, error)
	ScanQuality(ctx context.Context, studyID string, opts quality.DetectorOptions) (domain.QualityScanReport, error)
}

// MaintenanceService provides administrative consistency and compaction tasks.
type MaintenanceService interface {
	CheckWithOptions(ctx context.Context, opts maintenance.CheckOptions) (*maintenance.CheckResult, error)
	CompactStudy(ctx context.Context, studyID string) error
}

// HTTPAuthService groups the authentication and token administration
// capabilities used by the HTTP transport.
type HTTPAuthService interface {
	Enabled() bool
	IssueNonce() ([]byte, error)
	ValidateProof(ctx context.Context, name string, nonce, proof []byte) (auth.TokenRecord, error)
	CreateToken(ctx context.Context, name string, role auth.Role) (string, auth.TokenRecord, error)
	ListTokens(ctx context.Context) ([]auth.TokenRecord, error)
	RevokeByID(ctx context.Context, id int64) error
}

// RuntimeService exposes operational data used by transport endpoints.
type RuntimeService interface {
	Audit(action, studyID string, detail map[string]interface{})
	DataDir() string
	Stats(ctx context.Context) map[string]interface{}
	StorageStats(ctx context.Context) map[string]interface{}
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
	CreateStudy(ctx context.Context, study *domain.Study) error
	GetStudy(ctx context.Context, studyID string) (*domain.Study, error)
	ListStudies(ctx context.Context) []string
	FindStudies(ctx context.Context, attrs map[string]string) ([]*domain.Study, error)
	UpdateStudy(ctx context.Context, study *domain.Study) error
	DeleteStudyWithAuditDetail(ctx context.Context, studyID string, detail map[string]interface{}) error
}

// TCPEventService is the event subset used by the TCP protocol.
type TCPEventService interface {
	AppendEvents(ctx context.Context, studyID string, events []domain.Event) error
	QueryEvents(ctx context.Context, studyID string, filter domain.QueryEventsFilter) ([]domain.Event, error)
}

// TCPSignalWriteService is the write subset used by the TCP protocol.
type TCPSignalWriteService interface {
	WriteSample(ctx context.Context, studyID string, channelID uint16, sampleIndex uint64, value int16) error
	WriteContinuousBatch(ctx context.Context, studyID string, channelID uint16, startIndex uint64, dataType uint8, data interface{}) (int, error)
	FlushMemTable(ctx context.Context, studyID string) error
}

// TCPAuthService is the proof-authentication capability used during a TCP
// handshake.
type TCPAuthService interface {
	Enabled() bool
	ValidateTCPProof(ctx context.Context, name string, nonce, proof []byte) (auth.TokenRecord, error)
}

// TCPRuntimeService is the operational subset used by TCP sessions.
type TCPRuntimeService interface {
	Audit(action, studyID string, detail map[string]interface{})
	Stats(ctx context.Context) map[string]interface{}
	StorageStats(ctx context.Context) map[string]interface{}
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
