package application

import (
	"context"
	"errors"
	"testing"

	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/errdefs"
)

type qualityOperationsStub struct {
	QualityOperations
	added         []domain.QualityAnnotation
	annotations   []domain.QualityAnnotation
	summaries     []domain.QualitySummary
	overviewCalls int
}

func (s *qualityOperationsStub) QueryQualityOverview(_ context.Context, _ domain.QueryQualityFilter) ([]domain.QualityAnnotation, []domain.QualitySummary, error) {
	s.overviewCalls++
	return s.annotations, s.summaries, nil
}

func (s *qualityOperationsStub) AddQualityAnnotation(_ context.Context, annotation domain.QualityAnnotation) (domain.QualityAnnotation, error) {
	s.added = append(s.added, annotation)
	return annotation, nil
}

func (s *qualityOperationsStub) QueryQualityAnnotations(context.Context, domain.QueryQualityFilter) ([]domain.QualityAnnotation, error) {
	return s.annotations, nil
}

func TestQualityServiceAttributesAndValidatesManualAnnotation(t *testing.T) {
	operations := &qualityOperationsStub{}
	service := NewQualityService(
		channelExportStudyStub{study: &domain.StudyMetadata{
			StudyID: "study", EndIndex: 100,
			Channels: []domain.ChannelDef{{ChannelID: 2}},
		}},
		operations,
	)
	channelID := uint16(2)
	stored, err := service.AddQualityAnnotationByOperator(context.Background(), domain.QualityAnnotation{
		StudyID: "study", ChannelID: &channelID,
		StartIndex: 10, EndIndex: 20,
		Type: domain.QualityTypeFlatline,
	}, "reviewer")
	if err != nil {
		t.Fatalf("AddQualityAnnotationByOperator: %v", err)
	}
	if stored.Source != domain.QualitySourceManual || stored.Severity != domain.QualitySeverityWarning ||
		stored.Confidence != 1 || stored.ReviewedBy != "reviewer" {
		t.Fatalf("annotation defaults not applied: %+v", stored)
	}

	invalidChannel := uint16(7)
	_, err = service.AddQualityAnnotationByOperator(context.Background(), domain.QualityAnnotation{
		StudyID: "study", ChannelID: &invalidChannel,
		StartIndex: 10, EndIndex: 20,
		Type: domain.QualityTypeFlatline,
	}, "reviewer")
	if !errors.Is(err, errdefs.ErrNotFound) {
		t.Fatalf("error = %v, want not found", err)
	}
	if len(operations.added) != 1 {
		t.Fatalf("stored annotations = %d, want 1", len(operations.added))
	}
}

func TestQualityServiceOwnsSignalFilterPolicy(t *testing.T) {
	channelID := uint16(2)
	operations := &qualityOperationsStub{annotations: []domain.QualityAnnotation{
		{StudyID: "study", ChannelID: &channelID, StartIndex: 10, EndIndex: 20, Type: domain.QualityTypeFlatline, Severity: domain.QualitySeverityBad},
		{StudyID: "study", ChannelID: &channelID, StartIndex: 30, EndIndex: 40, Type: domain.QualityTypeSpike, Severity: domain.QualitySeverityInfo},
	}}
	service := NewQualityService(
		channelExportStudyStub{study: &domain.StudyMetadata{
			StudyID: "study", Channels: []domain.ChannelDef{{ChannelID: 2}},
		}},
		operations,
	)
	start, end := uint64(0), uint64(50)
	decision, err := service.ReviewSignalQuality(context.Background(), SignalQualityReview{
		Filter: domain.QueryQualityFilter{
			StudyID: "study", ChannelID: &channelID, StartIndex: &start, EndIndex: &end,
		},
		IncludeMarks: true, FilterMode: QualityFilterExcludeBad,
	})
	if err != nil {
		t.Fatalf("ReviewSignalQuality: %v", err)
	}
	if len(decision.Annotations) != 2 || len(decision.Blocking) != 1 {
		t.Fatalf("unexpected decision: %+v", decision)
	}

	_, err = service.ReviewSignalQuality(context.Background(), SignalQualityReview{
		Filter: domain.QueryQualityFilter{StudyID: "study"}, FilterMode: "unknown",
	})
	if !errors.Is(err, errdefs.ErrInvalidArgument) {
		t.Fatalf("error = %v, want invalid argument", err)
	}
}

func TestQualityServiceReturnsOneOverviewSnapshot(t *testing.T) {
	operations := &qualityOperationsStub{
		annotations: []domain.QualityAnnotation{{StudyID: "study", Type: domain.QualityTypeFlatline}},
		summaries:   []domain.QualitySummary{{StudyID: "study", AnnotationCount: 1}},
	}
	service := NewQualityService(
		channelExportStudyStub{study: &domain.StudyMetadata{StudyID: "study"}},
		operations,
	)

	overview, err := service.QueryQualityOverview(context.Background(), domain.QueryQualityFilter{StudyID: "study"})

	if err != nil {
		t.Fatalf("QueryQualityOverview: %v", err)
	}
	if overview.Count != 1 || len(overview.Annotations) != 1 || len(overview.Summaries) != 1 {
		t.Fatalf("unexpected overview: %+v", overview)
	}
	if operations.overviewCalls != 1 {
		t.Fatalf("overview calls = %d, want 1", operations.overviewCalls)
	}
}
