package application

import (
	"context"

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

// ImportService manages file ingestion and resumable import jobs.
type ImportService interface {
	ImportEDFResume(ctx context.Context, jobID string) (*domain.Study, error)
	ImportEDFWithSource(ctx context.Context, filePath string, attrs domain.StudyAttrs, source *domain.SourceFileMetadata) (*domain.Study, error)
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
