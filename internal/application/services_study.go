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
	DeleteStudy(ctx context.Context, studyID string) error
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

// EDFImportService accepts an EDF stream without exposing adapter-local paths
// to the application or database boundaries.
type EDFImportService interface {
	ImportEDF(ctx context.Context, source io.Reader, originalName string, attrs domain.StudyAttrs, metadata *domain.SourceFileMetadata) (*domain.StudyMetadata, error)
}

// FileTransferService owns uploaded and generated files for protocol transfers.
type FileTransferService interface {
	EDFImportService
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
	DeleteStudy(ctx context.Context, studyID string) error
}
