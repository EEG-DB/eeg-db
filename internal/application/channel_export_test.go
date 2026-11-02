package application

import (
	"context"
	"errors"
	"testing"

	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/errdefs"
	"github.com/eegdb/eegdb-storage/pkg/query"
)

type channelExportStudyStub struct {
	study *domain.StudyMetadata
}

func (s channelExportStudyStub) GetStudyMetadata(context.Context, string) (*domain.StudyMetadata, error) {
	return s.study, nil
}

type channelExportSignalStub struct {
	requests []SignalQuery
	result   SignalQueryResult
}

func (s *channelExportSignalStub) QuerySignal(_ context.Context, request SignalQuery) (SignalQueryResult, error) {
	s.requests = append(s.requests, request)
	return s.result, nil
}

func TestChannelExportDefaultsToStudyEndAndDelegatesTypedQuery(t *testing.T) {
	signals := &channelExportSignalStub{result: SignalQueryResult{ChannelResult: query.ChannelResult{
		ChannelID: 2, SampleCount: 2, DataType: "float64", Samples: query.Float64Values([]float64{1.5, 2.5}),
	}}}
	service := NewChannelExportService(
		channelExportStudyStub{study: &domain.StudyMetadata{StudyID: "study-1", EndIndex: 12}},
		signals,
	)

	result, err := service.QueryChannelExport(context.Background(), ChannelExportQuery{
		StudyID: "study-1", ChannelID: 2, StartIndex: 10, MaxSamples: 10,
	})
	if err != nil {
		t.Fatalf("QueryChannelExport: %v", err)
	}
	if result.EndIndex != 12 || result.DataType != "float64" || result.Count != 2 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if len(signals.requests) != 1 {
		t.Fatalf("query calls = %d, want 1", len(signals.requests))
	}
	request := signals.requests[0]
	if !request.UseIndex || request.StartIndex != 10 || request.EndIndex != 12 {
		t.Fatalf("unexpected signal query: %+v", request)
	}
}

func TestChannelExportRejectsLimitBeforeReadingSamples(t *testing.T) {
	signals := &channelExportSignalStub{}
	service := NewChannelExportService(
		channelExportStudyStub{study: &domain.StudyMetadata{StudyID: "study-1", EndIndex: 20}},
		signals,
	)

	_, err := service.QueryChannelExport(context.Background(), ChannelExportQuery{
		StudyID: "study-1", ChannelID: 2, MaxSamples: 10,
	})
	if !errors.Is(err, errdefs.ErrLimitExceeded) {
		t.Fatalf("error = %v, want limit exceeded", err)
	}
	if len(signals.requests) != 0 {
		t.Fatalf("query calls = %d, want 0", len(signals.requests))
	}
}
