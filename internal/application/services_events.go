package application

import (
	"context"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/quality"
)

// EventService manages study events and derived trials.
type EventService interface {
	AppendEvents(ctx context.Context, studyID string, events []domain.Event) error
	QueryEvents(ctx context.Context, studyID string, filter domain.QueryEventsFilter) ([]domain.Event, error)
	QueryTrials(ctx context.Context, studyID string, filter domain.QueryTrialsFilter) ([]domain.Trial, error)
}

// TCPEventService is the event subset used by the TCP protocol.
type TCPEventService interface {
	AppendEvents(ctx context.Context, studyID string, events []domain.Event) error
	QueryEvents(ctx context.Context, studyID string, filter domain.QueryEventsFilter) ([]domain.Event, error)
}

// QualityOperations is the database-facing quality capability.
type QualityOperations interface {
	AddQualityAnnotation(ctx context.Context, annotation domain.QualityAnnotation) (domain.QualityAnnotation, error)
	QueryQualityAnnotations(ctx context.Context, filter domain.QueryQualityFilter) ([]domain.QualityAnnotation, error)
	QualityScore(ctx context.Context, filter domain.QueryQualityFilter) (domain.QualityScore, error)
	QualitySummaries(ctx context.Context, studyID string) ([]domain.QualitySummary, error)
	ScanQuality(ctx context.Context, studyID string, opts quality.DetectorOptions) (domain.QualityScanReport, error)
}

type QualityScoreService interface {
	QualityScore(ctx context.Context, filter domain.QueryQualityFilter) (domain.QualityScore, error)
}

// QualityService owns validation, operator attribution, and query filtering
// policy in addition to delegating quality persistence and scoring.
type QualityService interface {
	AddQualityAnnotationByOperator(ctx context.Context, annotation domain.QualityAnnotation, operator string) (domain.QualityAnnotation, error)
	QueryQualityAnnotations(ctx context.Context, filter domain.QueryQualityFilter) ([]domain.QualityAnnotation, error)
	QualityScore(ctx context.Context, filter domain.QueryQualityFilter) (domain.QualityScore, error)
	QualitySummaries(ctx context.Context, studyID string) ([]domain.QualitySummary, error)
	ScanQuality(ctx context.Context, studyID string, opts quality.DetectorOptions) (domain.QualityScanReport, error)
	ReviewSignalQuality(ctx context.Context, request SignalQualityReview) (SignalQualityDecision, error)
}
