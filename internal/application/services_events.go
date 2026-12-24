package application

import (
	"context"
	"strings"

	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
)

// EventOperations is the persistence-facing event capability.
type EventOperations interface {
	AppendEvents(ctx context.Context, studyID string, events []domain.Event) error
	ReplaceEvents(ctx context.Context, studyID string, events []domain.Event) error
	QueryEvents(ctx context.Context, studyID string, filter domain.QueryEventsFilter) ([]domain.Event, error)
}

// EventService manages stored study events.
type EventService interface {
	AppendEvents(ctx context.Context, studyID string, events []domain.Event) error
	ReplaceEvents(ctx context.Context, studyID string, events []domain.Event) error
	QueryEvents(ctx context.Context, studyID string, filter domain.QueryEventsFilter) ([]domain.Event, error)
}

// TCPEventService is the event subset used by the TCP protocol.
type TCPEventService interface {
	AppendEvents(ctx context.Context, studyID string, events []domain.Event) error
	QueryEvents(ctx context.Context, studyID string, filter domain.QueryEventsFilter) ([]domain.Event, error)
}

type eventService struct {
	operations EventOperations
}

func NewEventService(operations EventOperations) EventService {
	return &eventService{operations: operations}
}

func (s *eventService) AppendEvents(ctx context.Context, studyID string, events []domain.Event) error {
	if len(events) == 0 {
		return domain.InvalidArgument("events is required")
	}
	normalized, err := domain.ValidateEvents(events)
	if err != nil {
		return domain.InvalidArgument(err.Error())
	}
	return s.operations.AppendEvents(ctx, studyID, normalized)
}

func (s *eventService) ReplaceEvents(ctx context.Context, studyID string, events []domain.Event) error {
	normalized, err := domain.ValidateEvents(events)
	if err != nil {
		return domain.InvalidArgument(err.Error())
	}
	return s.operations.ReplaceEvents(ctx, studyID, normalized)
}

func (s *eventService) QueryEvents(ctx context.Context, studyID string, filter domain.QueryEventsFilter) ([]domain.Event, error) {
	filter.Type = strings.ToLower(strings.TrimSpace(filter.Type))
	filter.TrialID = strings.TrimSpace(filter.TrialID)
	filter.Source = strings.TrimSpace(filter.Source)
	return s.operations.QueryEvents(ctx, studyID, filter)
}

// QualityOperations is the database-facing quality capability.
type QualityOperations interface {
	AddQualityAnnotation(ctx context.Context, annotation domain.QualityAnnotation) (domain.QualityAnnotation, error)
	UpdateQualityAnnotation(ctx context.Context, annotation domain.QualityAnnotation) (domain.QualityAnnotation, error)
	DeleteQualityAnnotation(ctx context.Context, studyID string, annotationID int64) error
	QueryQualityAnnotations(ctx context.Context, filter domain.QueryQualityFilter) ([]domain.QualityAnnotation, error)
	QualitySummaries(ctx context.Context, studyID string) ([]domain.QualitySummary, error)
	QueryQualityOverview(ctx context.Context, filter domain.QueryQualityFilter) ([]domain.QualityAnnotation, []domain.QualitySummary, error)
}

// QualityService owns validation, operator attribution, and range normalization
// policy in addition to delegating quality annotation persistence.
type QualityService interface {
	AddQualityAnnotationByOperator(ctx context.Context, annotation domain.QualityAnnotation, operator string) (domain.QualityAnnotation, error)
	UpdateQualityAnnotationByOperator(ctx context.Context, annotation domain.QualityAnnotation, operator string) (domain.QualityAnnotation, error)
	DeleteQualityAnnotation(ctx context.Context, studyID string, annotationID int64) error
	QueryQualityAnnotations(ctx context.Context, filter domain.QueryQualityFilter) ([]domain.QualityAnnotation, error)
	QualitySummaries(ctx context.Context, studyID string) ([]domain.QualitySummary, error)
	QueryQualityOverview(ctx context.Context, filter domain.QueryQualityFilter) (QualityOverview, error)
}

type QualityOverview struct {
	StudyID     string                     `json:"study_id"`
	Count       int                        `json:"count"`
	Annotations []domain.QualityAnnotation `json:"annotations"`
	Summaries   []domain.QualitySummary    `json:"summaries"`
}
