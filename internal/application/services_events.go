package application

import (
	"context"
	"strings"

	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/errdefs"
	"github.com/eegdb/eegdb-storage/pkg/quality"
)

// EventOperations is the persistence-facing event capability.
type EventOperations interface {
	AppendEvents(ctx context.Context, studyID string, events []domain.Event) error
	ReplaceEvents(ctx context.Context, studyID string, events []domain.Event) error
	QueryEvents(ctx context.Context, studyID string, filter domain.QueryEventsFilter) ([]domain.Event, error)
	QueryTrials(ctx context.Context, studyID string, filter domain.QueryTrialsFilter) ([]domain.Trial, error)
}

// EventService manages study events and derived trials.
type EventService interface {
	AppendEvents(ctx context.Context, studyID string, events []domain.Event) error
	ReplaceEvents(ctx context.Context, studyID string, events []domain.Event) error
	QueryEvents(ctx context.Context, studyID string, filter domain.QueryEventsFilter) ([]domain.Event, error)
	QueryTrials(ctx context.Context, studyID string, filter domain.QueryTrialsFilter) ([]domain.Trial, error)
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
		return errdefs.InvalidArgument("events is required")
	}
	normalized, err := domain.ValidateEvents(events)
	if err != nil {
		return errdefs.InvalidArgument(err.Error())
	}
	return s.operations.AppendEvents(ctx, studyID, normalized)
}

func (s *eventService) ReplaceEvents(ctx context.Context, studyID string, events []domain.Event) error {
	normalized, err := domain.ValidateEvents(events)
	if err != nil {
		return errdefs.InvalidArgument(err.Error())
	}
	return s.operations.ReplaceEvents(ctx, studyID, normalized)
}

func (s *eventService) QueryEvents(ctx context.Context, studyID string, filter domain.QueryEventsFilter) ([]domain.Event, error) {
	filter.Type = strings.ToLower(strings.TrimSpace(filter.Type))
	filter.TrialID = strings.TrimSpace(filter.TrialID)
	filter.Source = strings.TrimSpace(filter.Source)
	return s.operations.QueryEvents(ctx, studyID, filter)
}

func (s *eventService) QueryTrials(ctx context.Context, studyID string, filter domain.QueryTrialsFilter) ([]domain.Trial, error) {
	filter.TrialID = strings.TrimSpace(filter.TrialID)
	filter.StimulusCode = strings.TrimSpace(filter.StimulusCode)
	filter.ResponseCode = strings.TrimSpace(filter.ResponseCode)
	filter.Condition = strings.TrimSpace(filter.Condition)
	return s.operations.QueryTrials(ctx, studyID, filter)
}

// QualityOperations is the database-facing quality capability.
type QualityOperations interface {
	AddQualityAnnotation(ctx context.Context, annotation domain.QualityAnnotation) (domain.QualityAnnotation, error)
	UpdateQualityAnnotation(ctx context.Context, annotation domain.QualityAnnotation) (domain.QualityAnnotation, error)
	DeleteQualityAnnotation(ctx context.Context, studyID string, annotationID int64) error
	QueryQualityAnnotations(ctx context.Context, filter domain.QueryQualityFilter) ([]domain.QualityAnnotation, error)
	QualityScore(ctx context.Context, filter domain.QueryQualityFilter) (domain.QualityScore, error)
	QualitySummaries(ctx context.Context, studyID string) ([]domain.QualitySummary, error)
	QueryQualityOverview(ctx context.Context, filter domain.QueryQualityFilter) ([]domain.QualityAnnotation, []domain.QualitySummary, error)
	ScanQuality(ctx context.Context, studyID string, opts quality.DetectorOptions) (domain.QualityScanReport, error)
}

type QualityScoreService interface {
	QualityScore(ctx context.Context, filter domain.QueryQualityFilter) (domain.QualityScore, error)
}

// QualityService owns validation, operator attribution, and query filtering
// policy in addition to delegating quality persistence and scoring.
type QualityService interface {
	AddQualityAnnotationByOperator(ctx context.Context, annotation domain.QualityAnnotation, operator string) (domain.QualityAnnotation, error)
	UpdateQualityAnnotationByOperator(ctx context.Context, annotation domain.QualityAnnotation, operator string) (domain.QualityAnnotation, error)
	DeleteQualityAnnotation(ctx context.Context, studyID string, annotationID int64) error
	QueryQualityAnnotations(ctx context.Context, filter domain.QueryQualityFilter) ([]domain.QualityAnnotation, error)
	QualityScore(ctx context.Context, filter domain.QueryQualityFilter) (domain.QualityScore, error)
	QualitySummaries(ctx context.Context, studyID string) ([]domain.QualitySummary, error)
	QueryQualityOverview(ctx context.Context, filter domain.QueryQualityFilter) (QualityOverview, error)
	ScanQuality(ctx context.Context, studyID string, opts quality.DetectorOptions) (domain.QualityScanReport, error)
	ReviewSignalQuality(ctx context.Context, request SignalQualityReview) (SignalQualityDecision, error)
}

type QualityOverview struct {
	StudyID     string                     `json:"study_id"`
	Count       int                        `json:"count"`
	Annotations []domain.QualityAnnotation `json:"annotations"`
	Summaries   []domain.QualitySummary    `json:"summaries"`
}
