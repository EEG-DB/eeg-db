package application

import (
	"context"

	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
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

// ResearchService is pinned to the same lease as StudyService. Scopes are
// derived by Storage from the persisted instance rather than transport input.
type ResearchService interface {
	SetIngestState(context.Context, string, string, string) error
	People() *domain.People
	Reviews(study, actor string) domain.Reviews
	Freeze(context.Context, string, domain.DatasetRequest, int) (*domain.Dataset, error)
	ListDatasets(context.Context) ([]domain.DatasetSummary, error)
	Manifest(context.Context, string) (domain.Dataset, error)
	CheckDataset(context.Context, string) (domain.LeakageReport, error)
	CheckDuplicates(context.Context, []string, string, int) (domain.DuplicateReport, error)
	ReadWindows(context.Context, string, []domain.SignalWindow, int, int) ([]domain.WindowResult, error)
}

// ReviewScope takes only a session principal. Storage enforces the same
// owner, publication and blind collection rules for both protocols.
func ReviewScope(service ResearchService, study, actor string) (domain.Reviews, error) {
	if service == nil {
		return domain.Reviews{}, domain.Busy("research unavailable")
	}
	if actor == "" {
		return domain.Reviews{}, domain.InvalidArgument("authenticated account required")
	}
	return service.Reviews(study, actor), nil
}

func ReadWindows(ctx context.Context, service ResearchService, studies StudyMetadataReader, signals MultiSignalQueryService, snapshot string, windows []SignalWindow, maxSamples, maxReadSamples int) ([]WindowResult, error) {
	if snapshot == "" {
		return domain.QueryWindows(ctx, studies, signals, windows, maxSamples, maxReadSamples)
	}
	if service == nil {
		return nil, domain.NotFound("snapshot", snapshot)
	}
	return service.ReadWindows(ctx, snapshot, windows, maxSamples, maxReadSamples)
}

// Merge is the existing HTTP and TCP merge-history projection.
type Merge struct {
	ID string `json:"merge_id"`
	domain.Resolution
	Operator string `json:"operator"`
	Created  string `json:"created"`
	UndoneBy string `json:"undone_by,omitempty"`
	Undone   string `json:"undone,omitempty"`
}

func MergeHistory(ctx context.Context, p *domain.People, person string) ([]Merge, error) {
	h, err := p.PersonHistory(ctx, person)
	if err != nil {
		return nil, err
	}
	out := []Merge{}
	for _, d := range h {
		if d.Merged {
			out = append(out, Merge{d.ID, d.Resolution, d.Operator, d.Created, d.UndoneBy, d.Undone})
		}
	}
	return out, nil
}
func UndoReason(reason string) string {
	if reason == "" {
		return "administrator requested undo"
	}
	return reason
}
