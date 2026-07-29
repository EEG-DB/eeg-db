package application

import (
	"context"
	"io"

	"github.com/eegdb/eegdb/pkg/domain"
)

// StudyService manages study metadata.
type StudyService interface {
	CreateStudy(ctx context.Context, study *domain.Study) error
	GetStudy(ctx context.Context, studyID string) (*domain.Study, error)
	ListStudies(ctx context.Context) ([]string, error)
	FindStudies(ctx context.Context, attrs map[string]string) ([]*domain.Study, error)
	UpdateStudy(ctx context.Context, study *domain.Study) error
	DeleteStudyWithAuditDetail(ctx context.Context, studyID string, detail map[string]interface{}) error
}

// ImportBackend is the database-facing ingestion capability used by the file
// transfer use case.
type ImportBackend interface {
	ImportEDFResume(ctx context.Context, jobID string) (*domain.Study, error)
	ImportEDFWithSource(ctx context.Context, filePath string, attrs domain.StudyAttrs, source *domain.SourceFileMetadata) (*domain.Study, error)
}

// FileTransferBackend owns temporary files, resumable upload locations, and
// concrete study export formats.
type FileTransferBackend interface {
	SaveUpload(ctx context.Context, source io.Reader, originalName string) (string, error)
	Remove(path string) error
	LoadImportSource(jobID string) (string, error)
	ExportStudy(ctx context.Context, study *domain.Study) (*ExportArtifact, error)
}

// FileTransferService owns uploaded and generated files for HTTP transfers.
type FileTransferService interface {
	ImportEDF(ctx context.Context, source io.Reader, originalName string, attrs domain.StudyAttrs, metadata *domain.SourceFileMetadata) (*domain.Study, error)
	ImportEDFResume(ctx context.Context, jobID string) (*domain.Study, error)
	ExportEDF(ctx context.Context, studyID string) (*ExportArtifact, error)
}

// TCPStudyService is the metadata subset used by the TCP protocol.
type TCPStudyService interface {
	CreateStudy(ctx context.Context, study *domain.Study) error
	GetStudy(ctx context.Context, studyID string) (*domain.Study, error)
	ListStudies(ctx context.Context) ([]string, error)
	FindStudies(ctx context.Context, attrs map[string]string) ([]*domain.Study, error)
	UpdateStudy(ctx context.Context, study *domain.Study) error
	DeleteStudyWithAuditDetail(ctx context.Context, studyID string, detail map[string]interface{}) error
}
