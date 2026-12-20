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

// AnnotationService stores immutable revisions in the leased study database.
// Ownership and publication decisions belong to the platform.
type AnnotationService interface {
	CreateAnnotationSet(context.Context, string, domain.AnnotationSetInfo, []domain.Annotation) (domain.AnnotationRevision, error)
	SaveAnnotationRevision(context.Context, string, string, int64, []domain.Annotation) (domain.AnnotationRevision, error)
	GetAnnotationRevision(context.Context, string, string, int64) (domain.AnnotationRevision, error)
	AnnotationHistory(context.Context, string, string) ([]domain.AnnotationRevision, error)
	DeleteAnnotationSet(context.Context, string, string) error
}
