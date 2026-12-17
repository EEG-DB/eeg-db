package application

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	domain "github.com/EEG-DB/eegdb-storage"
)

type multiSignalQueryStub struct {
	requests []map[uint16]domain.IndexRange
	results  map[uint16]domain.SampleBatch
}

func (s *multiSignalQueryStub) QueryChannelsByIndex(_ context.Context, _ string, ranges map[uint16]domain.IndexRange) (map[uint16]domain.SampleBatch, error) {
	s.requests = append(s.requests, ranges)
	return s.results, nil
}

func TestMultiSignalQueryUsesOneBatchForMixedTypes(t *testing.T) {
	signals := &multiSignalQueryStub{results: map[uint16]domain.SampleBatch{
		1: {DataType: domain.DataTypeFLOAT32, Float32: []float32{1, 2}},
		2: {DataType: domain.DataTypeINT64, Int64: []int64{3, 4}},
	}}
	study := &domain.StudyMetadata{StudyID: "study", EndIndex: 12, Channels: []domain.ChannelDef{
		{ChannelID: 1, DataType: domain.DataTypeFLOAT32},
		{ChannelID: 2, DataType: domain.DataTypeINT64},
		{ChannelID: 3, DataType: domain.DataTypeADC_RAW_INT24},
	}}
	service := NewMultiSignalQueryService(channelExportStudyStub{study: study}, signals)
	result, err := service.QuerySignals(context.Background(), MultiSignalQuery{StudyID: "study", ChannelIDs: []uint16{2, 3, 1}, StartIndex: 10, MaxSamples: 10})
	require.NoError(t, err)
	require.Equal(t, uint64(12), result.EndIndex)
	require.Equal(t, 4, result.SampleCount)
	require.Len(t, result.Channels, 3)
	require.Len(t, signals.requests, 1)
	require.Len(t, signals.requests[0], 3)
	for _, span := range signals.requests[0] {
		require.Equal(t, domain.IndexRange{Start: 10, End: 12}, span)
	}
	require.Equal(t, []int64{3, 4}, result.Channels[0].Samples.Int64)
	require.Equal(t, "int24", result.Channels[1].DataType)
	require.Zero(t, result.Channels[1].SampleCount)
	require.Equal(t, []float32{1, 2}, result.Channels[2].Samples.Float32)
}

func TestMultiSignalReferenceUsesOneReadAndIndependentLengths(t *testing.T) {
	study := &domain.StudyMetadata{StudyID: "study", EndIndex: 3}
	for id := uint16(0); id < 3; id++ {
		study.Channels = append(study.Channels, domain.ChannelDef{ChannelID: id, DataType: domain.DataTypeADC_RAW_INT16, PhysicalMin: -32768, PhysicalMax: 32767})
	}
	signals := &multiSignalQueryStub{results: map[uint16]domain.SampleBatch{
		0: {Int16: []int16{110}}, 1: {Int16: []int16{10, 20, 30}}, 2: {Int16: []int16{30, 40}},
	}}
	service := NewMultiSignalQueryService(channelExportStudyStub{study: study}, signals)
	result, err := service.QuerySignals(context.Background(), MultiSignalQuery{StudyID: "study", ChannelIDs: []uint16{0, 1}, References: []uint16{1, 2}})
	require.NoError(t, err)
	require.Len(t, signals.requests, 1)
	require.Len(t, signals.requests[0], 3)
	require.Equal(t, 3, result.SampleCount)
	require.Equal(t, []float64{90}, result.Channels[0].Samples.Float64)
	require.Equal(t, []float64{-10, -10}, result.Channels[1].Samples.Float64)
	require.Equal(t, "uV", result.Channels[1].Unit)
	require.Equal(t, []uint16{1, 2}, result.Channels[1].References)
	_, err = service.QuerySignals(context.Background(), MultiSignalQuery{StudyID: "study", ChannelIDs: []uint16{1}, References: []uint16{9}})
	require.Error(t, err)
	require.Len(t, signals.requests, 1)
}

func TestMultiSignalQueryEnforcesLimitBeforeReads(t *testing.T) {
	signals := &multiSignalQueryStub{}
	service := NewMultiSignalQueryService(
		channelExportStudyStub{study: &domain.StudyMetadata{StudyID: "study", EndIndex: 20, Channels: []domain.ChannelDef{{ChannelID: 1}, {ChannelID: 2}}}},
		signals,
	)

	_, err := service.QuerySignals(context.Background(), MultiSignalQuery{
		StudyID: "study", ChannelIDs: []uint16{1, 2}, MaxSamples: 10,
	})
	if !errors.Is(err, domain.ErrLimitExceeded) {
		t.Fatalf("error = %v, want limit exceeded", err)
	}
	if len(signals.requests) != 0 {
		t.Fatalf("signal reads = %d, want 0", len(signals.requests))
	}
}

func TestSingleQueryTimeDownsampleAndSparseReference(t *testing.T) {
	ctx := context.Background()
	study := &domain.StudyMetadata{StudyID: "s", Channels: []domain.ChannelDef{}}
	for id := range uint16(2) {
		study.Channels = append(study.Channels, domain.ChannelDef{ChannelID: id, SampleRate: 10, DataType: domain.DataTypeADC_RAW_INT16, DigitalMin: -2048, DigitalMax: 2047, PhysicalMin: -4096, PhysicalMax: 4094})
	}
	signals := &multiSignalQueryStub{results: map[uint16]domain.SampleBatch{
		0: {Int16: []int16{10, 20, 30, 40}, Spans: []domain.IndexRange{{Start: 2, End: 6}}},
		1: {Int16: []int16{1, 3, 4}, Spans: []domain.IndexRange{{Start: 2, End: 3}, {Start: 4, End: 6}}},
	}}
	svc := NewSignalQueryService(channelExportStudyStub{study: study}, signals)
	q := SignalQuery{StudyID: "s", StartTimeUS: 200000, EndTimeUS: 600000, Downsample: 2, Physical: true}
	result, err := svc.QuerySignal(ctx, q)
	require.NoError(t, err)
	require.Equal(t, domain.IndexRange{Start: 2, End: 6}, signals.requests[0][0])
	require.Equal(t, []float64{30, 70}, result.Samples.Float64)
	q.Downsample = 0
	q.References = []uint16{1}
	result, err = svc.QuerySignal(ctx, q)
	require.NoError(t, err)
	require.Equal(t, signals.results[1].Spans, result.Spans)
	require.Equal(t, []float64{18, 54, 72}, result.Samples.Float64)
}

func TestDownsampleReportsOnlyCompleteGroups(t *testing.T) {
	ch := domain.ChannelDef{ChannelID: 1, SampleRate: 10, DataType: domain.DataTypeADC_RAW_INT16}
	study := channelExportStudyStub{study: &domain.StudyMetadata{Channels: []domain.ChannelDef{ch}}}
	signals := &multiSignalQueryStub{results: map[uint16]domain.SampleBatch{1: {Int16: []int16{1, 3, 9}, Spans: []domain.IndexRange{{Start: 2, End: 5}}}}}
	svc := NewSignalQueryService(study, signals)
	query := SignalQuery{StudyID: "s", ChannelID: 1, StartTimeUS: 200000, Downsample: 2}
	result, err := svc.QuerySignal(context.Background(), query)
	require.NoError(t, err)
	require.Equal(t, []int16{2}, result.Samples.Int16)
	require.Equal(t, []domain.IndexRange{{Start: 2, End: 4}}, result.Spans)
	require.Equal(t, ^uint64(0), signals.requests[0][1].End)
	query.StartTimeUS = 0
	_, err = svc.QuerySignal(context.Background(), query)
	require.Error(t, err)
}

func TestSignalLimitsBeforeRead(t *testing.T) {
	study := channelExportStudyStub{study: &domain.StudyMetadata{StudyID: "s", EndIndex: 6, Channels: []domain.ChannelDef{{SampleRate: 1000, DataType: domain.DataTypeADC_RAW_INT16}, {ChannelID: 1, SampleRate: 1000, DataType: domain.DataTypeADC_RAW_INT16}}}}
	signals := &multiSignalQueryStub{}
	svc := NewSignalQueryService(study, signals)
	for _, q := range []SignalQuery{
		{EndTimeUS: 6000, MaxSamples: 3},
		{UseIndex: true, StartIndex: 1, MaxSamples: 3},
		{UseIndex: true, EndIndex: 6, Downsample: 2, MaxReadSamples: 5},
		{EndTimeUS: 6000, References: []uint16{1}, MaxReadSamples: 11},
	} {
		q.StudyID = "s"
		_, err := svc.QuerySignal(context.Background(), q)
		require.ErrorIs(t, err, domain.ErrLimitExceeded)
	}
	require.Empty(t, signals.requests)
}
