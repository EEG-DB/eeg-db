package application

import (
	"context"
	"math"
	"testing"
	"time"

	domain "github.com/EEG-DB/eegdb-storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type analysisOperationsStub struct {
	EventService
	MultiSignalQueryService
	study   *domain.StudyMetadata
	events  []domain.Event
	reads   [][]domain.ChannelResult
	readIdx int
}

func (s *analysisOperationsStub) GetStudyMetadata(_ context.Context, _ string) (*domain.StudyMetadata, error) {
	return s.study, nil
}

type qualityScoreStub struct {
	QualityService
	filters []domain.QueryQualityFilter
}

func (s *qualityScoreStub) QualityScore(_ context.Context, filter domain.QueryQualityFilter) (domain.QualityScore, error) {
	s.filters = append(s.filters, filter)
	return domain.QualityScore{
		StudyID:    filter.StudyID,
		ChannelID:  filter.ChannelID,
		StartIndex: valueOrZero(filter.StartIndex),
		EndIndex:   valueOrZero(filter.EndIndex),
	}, nil
}

func valueOrZero(value *uint64) uint64 {
	if value == nil {
		return 0
	}
	return *value
}

func (s *analysisOperationsStub) QueryEvents(_ context.Context, _ string, filter domain.QueryEventsFilter) ([]domain.Event, error) {
	if filter.Type == domain.EventTypeArtifact {
		return nil, nil
	}
	return s.events, nil
}

func (s *analysisOperationsStub) QuerySignals(_ context.Context, request MultiSignalQuery) (MultiSignalQueryResult, error) {
	result := s.reads[s.readIdx]
	s.readIdx++
	total := 0
	for _, channel := range result {
		total += channel.SampleCount
	}
	return MultiSignalQueryResult{
		StudyID: request.StudyID, StartIndex: request.StartIndex, EndIndex: request.EndIndex,
		SampleCount: total, Channels: result,
	}, nil
}

func TestEpochAnalysisHelpers(t *testing.T) {
	study := &domain.Study{
		RecordStartTime: time.Unix(10, 0),
		Channels: []domain.ChannelDef{
			{ChannelID: 1, SampleRate: 100},
			{ChannelID: 2, SampleRate: 100},
		},
	}
	rate, err := CommonSampleRate(study.Metadata(), []uint16{1, 2})
	require.NoError(t, err)
	assert.Equal(t, float64(100), rate)

	start, end := EpochIndexRange(study.Metadata(), 10_000_000, 11_000_000, rate)
	assert.Equal(t, uint64(0), start)
	assert.Equal(t, uint64(100), end)
}

func TestERPBaselineAndArtifactOverlap(t *testing.T) {
	values := []float64{1, 3, 10, 12}
	start, end := int64(-2), int64(0)
	ApplyBaseline(values, &start, &end, 2, 1000)
	assert.Equal(t, []float64{-1, 1, 8, 10}, values)

	artifacts := []domain.Event{{Type: domain.EventTypeArtifact, Onset: 100, Duration: 20, Code: "blink"}}
	assert.Len(t, indexArtifacts(artifacts).overlap(110, 130, false), 1)
	assert.Empty(t, indexArtifacts(artifacts).overlap(120, 130, false))
}

func TestAnalysisServiceBuildsEpochsAndERP(t *testing.T) {
	study := &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 1, SampleRate: 1000}}}
	operations := &analysisOperationsStub{
		study:  study.Metadata(),
		events: []domain.Event{{Onset: 1000}, {Onset: 2000}},
		reads: [][]domain.ChannelResult{
			{{ChannelID: 1, SampleCount: 3, DataType: "float64", Samples: domain.Float64Values([]float64{1, 3, 5})}},
		},
	}
	service := NewAnalysisService(operations, operations, operations, nil)

	epochs, err := service.QueryEpochs(context.Background(), EpochQuery{
		StudyID: "study", PostMS: 2, MaxSamples: 10,
	})
	require.NoError(t, err)
	assert.Equal(t, 2, epochs.Count)
	require.Equal(t, 1, operations.readIdx)
	assert.Equal(t, 4, epochs.TotalSamples)
	assert.Equal(t, []uint16{1}, epochs.Channels)

	operations.readIdx = 0
	erp, err := service.QueryERP(context.Background(), ERPQuery{
		StudyID: "study", PostMS: 2, Channels: []uint16{1}, MaxSamples: 10,
	})
	require.NoError(t, err)
	require.Len(t, erp.Channels, 1)
	assert.Equal(t, 2, erp.Count)
	assert.Equal(t, []float64{2, 4}, erp.Channels[0].Mean)
	assert.InDeltaSlice(t, []float64{1.414213562, 1.414213562}, erp.Channels[0].Std, 1e-8)
}

func TestAnalysisServiceEnforcesSampleLimitBeforeReading(t *testing.T) {
	study := &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 1, SampleRate: 1000}}}
	operations := &analysisOperationsStub{study: study.Metadata(), events: []domain.Event{{Onset: 1000}}}
	service := NewAnalysisService(operations, operations, operations, nil)

	_, err := service.QueryEpochs(context.Background(), EpochQuery{
		StudyID: "study", PostMS: 10, Channels: []uint16{1}, MaxSamples: 5,
	})

	var limitErr *QueryLimitError
	require.ErrorAs(t, err, &limitErr)
	assert.Equal(t, 10, limitErr.Requested)
	assert.Equal(t, 0, operations.readIdx)
}

func TestAnalysisServiceBuildsMultiGranularityQualityScores(t *testing.T) {
	quality := &qualityScoreStub{}
	study := (&domain.Study{
		StartIndex: 10,
		EndIndex:   30,
		Channels: []domain.ChannelDef{
			{ChannelID: 1},
			{ChannelID: 2},
		},
	}).Metadata()
	operations := &analysisOperationsStub{study: study}
	service := NewAnalysisService(operations, nil, nil, quality)

	result, err := service.QueryQualityScores(context.Background(), QualityScoresQuery{
		StudyID:      "study",
		Filter:       domain.QueryQualityFilter{StudyID: "study"},
		RangeSamples: 10,
		RangeStep:    10,
		MaxRanges:    10,
	})

	require.NoError(t, err)
	assert.Equal(t, "study", result.StudyID)
	assert.Len(t, result.Channels, 2)
	assert.Len(t, result.Ranges, 4)
	assert.Len(t, quality.filters, 7)
	assert.Nil(t, quality.filters[0].ChannelID)
	assert.Equal(t, uint64(10), result.Ranges[0].StartIndex)
	assert.Equal(t, uint64(20), result.Ranges[0].EndIndex)
}

func TestIncompleteEventCannotContributeToERP(t *testing.T) {
	study := &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 1, SampleRate: 10}, {ChannelID: 2, SampleRate: 10}}}
	ops := &analysisOperationsStub{study: study.Metadata(), events: []domain.Event{{Onset: 900000}}, reads: [][]domain.ChannelResult{{
		{ChannelID: 1, SampleCount: 4, Samples: domain.Int16Values([]int16{1, 2, 3, 4})},
		{ChannelID: 2, SampleCount: 2, Samples: domain.Int16Values([]int16{1, 2})},
	}}}
	service := NewAnalysisService(ops, ops, ops, nil)
	result, err := service.QueryERP(context.Background(), ERPQuery{StudyID: "s", Channels: []uint16{1, 2}, PreMS: 100, PostMS: 300})
	require.NoError(t, err)
	require.Zero(t, result.Count)
	require.Equal(t, 1, result.BoundaryCount)
	for _, ch := range result.Channels {
		require.Zero(t, ch.Count)
		require.Empty(t, ch.Mean)
	}
	ops.events = nil
	ep, err := service.QueryEpochs(context.Background(), EpochQuery{StudyID: "s", PreMS: 100, PostMS: 300})
	require.NoError(t, err)
	require.Equal(t, 10.0, ep.SampleRate)
	require.Equal(t, 1, ep.PreSamples)
}

func TestERPLargeOffset(t *testing.T) {
	study := &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 1, SampleRate: 1000, DataType: domain.DataTypeFLOAT64}}}
	ops := &analysisOperationsStub{study: study.Metadata(), events: []domain.Event{{Onset: 0}, {Onset: 1000}}, reads: [][]domain.ChannelResult{
		{{ChannelID: 1, SampleCount: 2, DataType: "float64", Samples: domain.Float64Values([]float64{1e9, 1e9 + 1})}},
	}}
	result, err := NewAnalysisService(ops, ops, ops, nil).QueryERP(context.Background(), ERPQuery{StudyID: "s", PostMS: 1, Channels: []uint16{1}})
	if err != nil {
		t.Fatal(err)
	}
	require.Equal(t, []float64{1e9 + 0.5}, result.Channels[0].Mean)
	require.Len(t, result.Channels, 1)
	require.InDelta(t, 0.7071067811865476, result.Channels[0].Std[0], 1e-12)
	require.InDelta(t, 0.5, result.Channels[0].SEM[0], 1e-12)
}

func TestArtifactIndexNestedWindows(t *testing.T) {
	events := []domain.Event{{Onset: 10, Code: "point"}, {Onset: 1, Duration: 30, Code: "long"}, {Onset: 4, Duration: 3, Code: "short"}}
	idx := indexArtifacts(events)
	require.Equal(t, "point", events[0].Code)
	require.Len(t, idx.overlap(7, 10, false), 1)
	require.Len(t, idx.overlap(10, 11, false), 2)
	require.Len(t, idx.overlap(10, 11, true), 1)
	require.Empty(t, idx.overlap(31, 32, false))
	require.Empty(t, idx.overlap(0, 1, true))
}

func TestMergedWindowsPreserveSparsePositions(t *testing.T) {
	study := &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 1, SampleRate: 1000}}}
	ops := &analysisOperationsStub{study: study.Metadata(), events: []domain.Event{{Onset: 0}, {Onset: 2000}, {Onset: 4000}, {Onset: 6000}},
		reads: [][]domain.ChannelResult{{{ChannelID: 1, SampleCount: 7,
			Spans:   []domain.IndexRange{{Start: 0, End: 2}, {Start: 3, End: 8}},
			Samples: domain.Float64Values([]float64{1, 2, 4, 5, 6, math.NaN(), 8})}}},
	}
	svc := NewAnalysisService(ops, ops, ops, nil)
	epochs, err := svc.QueryEpochs(context.Background(), EpochQuery{StudyID: "s", PostMS: 2})
	require.NoError(t, err)
	require.Equal(t, 1, ops.readIdx)
	require.Equal(t, 1, epochs.GapCount)
	require.Equal(t, 1, epochs.InvalidCount)
	require.Len(t, epochs.Epochs, 2)
	ch := epochs.Epochs[1].ChannelResults[0]
	require.Equal(t, []float64{5, 6}, ch.Samples.Float64)
	require.Equal(t, []domain.IndexRange{{Start: 4, End: 6}}, ch.Spans)
}

func TestERPBatchBoundAndBaselineIsolation(t *testing.T) {
	study := &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 1, SampleRate: 1000}}}
	input := []float64{2, 4, 10}
	ops := &analysisOperationsStub{study: study.Metadata(), events: []domain.Event{{Onset: 0}, {Onset: 1000}, {Onset: 2000}},
		reads: [][]domain.ChannelResult{
			{{ChannelID: 1, SampleCount: 3, Samples: domain.Float64Values(input)}},
			{{ChannelID: 1, SampleCount: 2, Samples: domain.Float64Values([]float64{10, 20})}},
		},
	}
	lo, hi := int64(0), int64(1)
	result, err := NewAnalysisService(ops, ops, ops, nil).QueryERP(context.Background(), ERPQuery{StudyID: "s", PostMS: 2, MaxSamples: 3, BaselineStartMS: &lo, BaselineEndMS: &hi})
	require.NoError(t, err)
	require.Equal(t, 2, ops.readIdx)
	require.Equal(t, 3, result.Count)
	require.Equal(t, []float64{0, 6}, result.Channels[0].Mean)
	require.Equal(t, []float64{2, 4, 10}, input)
}
