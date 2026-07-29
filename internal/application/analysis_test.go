package application

import (
	"context"
	"testing"
	"time"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/query"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type analysisOperationsStub struct {
	EventService
	SignalReadService
	events  []domain.Event
	reads   [][]query.ChannelResult
	readIdx int
}

func (s *analysisOperationsStub) QueryEvents(_ context.Context, _ string, filter domain.QueryEventsFilter) ([]domain.Event, error) {
	if filter.Type == domain.EventTypeArtifact {
		return nil, nil
	}
	return s.events, nil
}

func (s *analysisOperationsStub) QueryChannelsByIndex(
	_ context.Context,
	_ string,
	_ []uint16,
	_, _ uint64,
	_ bool,
	_ []uint16,
) ([]query.ChannelResult, error) {
	result := s.reads[s.readIdx]
	s.readIdx++
	return result, nil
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
	assert.Len(t, OverlappingArtifacts(artifacts, 110, 130), 1)
	assert.Empty(t, OverlappingArtifacts(artifacts, 120, 130))
}

func TestAnalysisServiceBuildsEpochsAndERP(t *testing.T) {
	study := &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 1, SampleRate: 1000}}}
	operations := &analysisOperationsStub{
		events: []domain.Event{{Onset: 1000}, {Onset: 2000}},
		reads: [][]query.ChannelResult{
			{{ChannelID: 1, SampleCount: 2, DataType: "float64", Samples: []float64{1, 3}}},
			{{ChannelID: 1, SampleCount: 2, DataType: "float64", Samples: []float64{3, 5}}},
		},
	}
	service := NewAnalysisService(operations, operations)

	epochs, err := service.QueryEpochs(context.Background(), EpochQuery{
		Study: study.Metadata(), StudyID: "study", PostMS: 2, Channels: []uint16{1}, MaxSamples: 10,
	})
	require.NoError(t, err)
	assert.Equal(t, 2, epochs.Count)
	assert.Equal(t, 4, epochs.TotalSamples)

	operations.readIdx = 0
	erp, err := service.QueryERP(context.Background(), ERPQuery{
		Study: study.Metadata(), StudyID: "study", PostMS: 2, Channels: []uint16{1}, MaxSamples: 10,
	})
	require.NoError(t, err)
	require.Len(t, erp.Channels, 1)
	assert.Equal(t, 2, erp.Count)
	assert.Equal(t, []float64{2, 4}, erp.Channels[0].Mean)
	assert.InDeltaSlice(t, []float64{1.414213562, 1.414213562}, erp.Channels[0].Std, 1e-8)
}

func TestAnalysisServiceEnforcesSampleLimitBeforeReading(t *testing.T) {
	study := &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 1, SampleRate: 1000}}}
	operations := &analysisOperationsStub{events: []domain.Event{{Onset: 1000}}}
	service := NewAnalysisService(operations, operations)

	_, err := service.QueryEpochs(context.Background(), EpochQuery{
		Study: study.Metadata(), StudyID: "study", PostMS: 10, Channels: []uint16{1}, MaxSamples: 5,
	})

	var limitErr *QueryLimitError
	require.ErrorAs(t, err, &limitErr)
	assert.Equal(t, 10, limitErr.Requested)
	assert.Equal(t, 0, operations.readIdx)
}
