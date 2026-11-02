package application

import (
	"context"
	"errors"
	"testing"

	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/errdefs"
	"github.com/eegdb/eegdb-storage/pkg/query"
)

type multiSignalQueryStub struct {
	requests []SignalQuery
	results  map[uint16]SignalQueryResult
}

func (s *multiSignalQueryStub) QuerySignal(_ context.Context, request SignalQuery) (SignalQueryResult, error) {
	s.requests = append(s.requests, request)
	return s.results[request.ChannelID], nil
}

func TestMultiSignalQueryUsesSingleChannelPolicyForEveryType(t *testing.T) {
	signals := &multiSignalQueryStub{results: map[uint16]SignalQueryResult{
		1: {ChannelResult: query.ChannelResult{ChannelID: 1, DataType: "float32", SampleCount: 2, Samples: query.Float32Values([]float32{1, 2})}},
		2: {ChannelResult: query.ChannelResult{ChannelID: 2, DataType: "int64", SampleCount: 2, Samples: query.Int64Values([]int64{3, 4})}},
	}}
	service := NewMultiSignalQueryService(
		channelExportStudyStub{study: &domain.StudyMetadata{StudyID: "study", EndIndex: 12}},
		signals,
	)

	result, err := service.QuerySignals(context.Background(), MultiSignalQuery{
		StudyID: "study", ChannelIDs: []uint16{1, 2}, StartIndex: 10, MaxSamples: 10,
	})
	if err != nil {
		t.Fatalf("QuerySignals: %v", err)
	}
	if result.EndIndex != 12 || result.SampleCount != 4 || len(result.Channels) != 2 {
		t.Fatalf("unexpected result: %+v", result)
	}
	for _, request := range signals.requests {
		if !request.UseIndex || request.StartIndex != 10 || request.EndIndex != 12 {
			t.Fatalf("unexpected single-channel request: %+v", request)
		}
	}
}

func TestMultiSignalQueryEnforcesLimitBeforeReads(t *testing.T) {
	signals := &multiSignalQueryStub{}
	service := NewMultiSignalQueryService(
		channelExportStudyStub{study: &domain.StudyMetadata{StudyID: "study", EndIndex: 20}},
		signals,
	)

	_, err := service.QuerySignals(context.Background(), MultiSignalQuery{
		StudyID: "study", ChannelIDs: []uint16{1, 2}, MaxSamples: 10,
	})
	if !errors.Is(err, errdefs.ErrLimitExceeded) {
		t.Fatalf("error = %v, want limit exceeded", err)
	}
	if len(signals.requests) != 0 {
		t.Fatalf("signal reads = %d, want 0", len(signals.requests))
	}
}
