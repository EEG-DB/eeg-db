// Package application defines the use-case boundary consumed by EEGDB
// transports. Protocol implementations depend on these interfaces instead of
// the concrete database facade.
package application

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/quality"
)

// ChannelQueryResult holds samples for one channel in a multi-channel query.
type ChannelQueryResult struct {
	ChannelID   uint16      `json:"channel_id"`
	SampleCount int         `json:"sample_count"`
	DataType    string      `json:"data_type"`
	Unit        string      `json:"unit,omitempty"`
	References  []uint16    `json:"references,omitempty"`
	Samples     interface{} `json:"samples"`
}

// CheckIssue describes one integrity finding.
type CheckIssue struct {
	Severity string `json:"severity"`
	StudyID  string `json:"study_id,omitempty"`
	FilePath string `json:"file_path,omitempty"`
	Message  string `json:"message"`
}

// CheckResult summarizes a read-only database integrity check.
type CheckResult struct {
	OK                     bool         `json:"ok"`
	Studies                int          `json:"studies"`
	ReferencedSSTables     int          `json:"referenced_sstables"`
	CheckedSSTables        int          `json:"checked_sstables"`
	CheckedBlocks          int          `json:"checked_blocks"`
	VerifiedChecksumBlocks int          `json:"verified_checksum_blocks"`
	MissingSSTables        int          `json:"missing_sstables"`
	CorruptSSTables        int          `json:"corrupt_sstables"`
	RemoteOnlySSTables     int          `json:"remote_only_sstables"`
	OrphanSSTables         int          `json:"orphan_sstables"`
	InvalidStudies         int          `json:"invalid_studies"`
	InvalidChannels        int          `json:"invalid_channels"`
	IndexRangeMismatches   int          `json:"index_range_mismatches"`
	BlockIndexGaps         int          `json:"block_index_gaps"`
	BlockIndexOverlaps     int          `json:"block_index_overlaps"`
	Issues                 []CheckIssue `json:"issues"`
}

// CheckOptions controls integrity check depth.
type CheckOptions struct {
	Quick bool
}

// AddIssue appends an integrity finding and updates the overall status.
func (r *CheckResult) AddIssue(severity, studyID, path, message string) {
	if severity == "error" {
		r.OK = false
	}
	r.Issues = append(r.Issues, CheckIssue{
		Severity: severity,
		StudyID:  studyID,
		FilePath: path,
		Message:  message,
	})
}

// ImportIncompleteError reports a resumable import failure.
type ImportIncompleteError struct {
	Study *domain.Study
	JobID string
	Cause error
}

func (e *ImportIncompleteError) Error() string {
	return fmt.Sprintf("import incomplete (resume_job_id=%s): %v", e.JobID, e.Cause)
}

func (e *ImportIncompleteError) Unwrap() error { return e.Cause }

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
	QueryChannelsByIndexContext(ctx context.Context, studyID string, channelIDs []uint16, startIndex, endIndex uint64, physical bool, referenceIDs []uint16) ([]ChannelQueryResult, error)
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
	CheckWithOptionsContext(ctx context.Context, opts CheckOptions) (*CheckResult, error)
	CompactStudyContext(ctx context.Context, studyID string) error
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
