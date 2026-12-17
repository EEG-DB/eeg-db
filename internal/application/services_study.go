package application

import (
	"context"

	domain "github.com/EEG-DB/eegdb-storage"
)

// StudyService manages study metadata.
type StudyService interface {
	CreateStudyMetadata(ctx context.Context, study *domain.StudyMetadata) (*domain.StudyMetadata, error)
	GetStudyMetadata(ctx context.Context, studyID string) (*domain.StudyMetadata, error)
	ListStudies(ctx context.Context) ([]string, error)
	ListStudyMetadata(ctx context.Context) ([]*domain.StudyMetadata, error)
	FindStudyMetadata(ctx context.Context, attrs map[string]string) ([]*domain.StudyMetadata, error)
	UpdateStudyMetadata(ctx context.Context, studyID string, update domain.StudyMetadataUpdate) (*domain.StudyMetadata, error)
	DeleteStudy(ctx context.Context, studyID string) error
}

// FileTransferBackend owns generated export files.
type FileTransferBackend interface {
	ExportStudy(ctx context.Context, studyID string) (*ExportArtifact, error)
}

// FileTransferService owns generated files for protocol transfers.
type FileTransferService interface {
	ExportEDF(ctx context.Context, studyID string) (*ExportArtifact, error)
}
