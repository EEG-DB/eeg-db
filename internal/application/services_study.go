package application

import (
	"context"
	"io"

	"github.com/eegdb/eegdb/pkg/domain"
)

// StudyService manages study metadata.
type StudyService interface {
	CreateStudyMetadata(ctx context.Context, study *domain.StudyMetadata) (*domain.StudyMetadata, error)
	GetStudyMetadata(ctx context.Context, studyID string) (*domain.StudyMetadata, error)
	ListStudies(ctx context.Context) ([]string, error)
	FindStudyMetadata(ctx context.Context, attrs map[string]string) ([]*domain.StudyMetadata, error)
	UpdateStudyMetadata(ctx context.Context, studyID string, update domain.StudyMetadataUpdate) (*domain.StudyMetadata, error)
	DeleteStudyWithAuditDetail(ctx context.Context, studyID string, detail map[string]interface{}) error
}

// ImportBackend is the database-facing ingestion capability used by the file
// transfer use case.
type ImportBackend interface {
	ImportEDFResume(ctx context.Context, jobID string) (*domain.Study, error)
	ImportUploadedEDF(ctx context.Context, filePath string, attrs domain.StudyAttrs, source *domain.SourceFileMetadata) (*domain.Study, error)
}

// FileTransferBackend owns temporary files, resumable upload locations, and
// concrete study export formats.
type FileTransferBackend interface {
	SaveUpload(ctx context.Context, source io.Reader, originalName string) (string, error)
	Remove(path string) error
	ExportStudy(ctx context.Context, studyID string) (*ExportArtifact, error)
}

// FileTransferService owns uploaded and generated files for HTTP transfers.
type FileTransferService interface {
	ImportEDF(ctx context.Context, source io.Reader, originalName string, attrs domain.StudyAttrs, metadata *domain.SourceFileMetadata) (*domain.StudyMetadata, error)
	ImportEDFResume(ctx context.Context, jobID string) (*domain.StudyMetadata, error)
	ExportEDF(ctx context.Context, studyID string) (*ExportArtifact, error)
}

// TCPStudyService is the metadata subset used by the TCP protocol.
type TCPStudyService interface {
	CreateStudyMetadata(ctx context.Context, study *domain.StudyMetadata) (*domain.StudyMetadata, error)
	GetStudyMetadata(ctx context.Context, studyID string) (*domain.StudyMetadata, error)
	ListStudies(ctx context.Context) ([]string, error)
	FindStudyMetadata(ctx context.Context, attrs map[string]string) ([]*domain.StudyMetadata, error)
	UpdateStudyMetadata(ctx context.Context, studyID string, update domain.StudyMetadataUpdate) (*domain.StudyMetadata, error)
	DeleteStudyWithAuditDetail(ctx context.Context, studyID string, detail map[string]interface{}) error
}
