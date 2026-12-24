package application

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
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

func TestSignalLimitsBeforeRead(t *testing.T) {
	study := channelExportStudyStub{study: &domain.StudyMetadata{StudyID: "s", EndIndex: 6, Channels: []domain.ChannelDef{{SampleRate: 1000, DataType: domain.DataTypeADC_RAW_INT16}, {ChannelID: 1, SampleRate: 1000, DataType: domain.DataTypeADC_RAW_INT16}}}}
	signals := &multiSignalQueryStub{}
	svc := NewSignalQueryService(study, signals)
	for _, q := range []SignalQuery{
		{EndTimeUS: 6000, MaxSamples: 3},
		{UseIndex: true, StartIndex: 1, MaxSamples: 3},
		{UseIndex: true, EndIndex: 6, MaxReadSamples: 5},
	} {
		q.StudyID = "s"
		_, err := svc.QuerySignal(context.Background(), q)
		require.ErrorIs(t, err, domain.ErrLimitExceeded)
	}
	require.Empty(t, signals.requests)
}
