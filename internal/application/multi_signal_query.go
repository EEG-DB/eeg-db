package application

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb-storage/pkg/errdefs"
	"github.com/eegdb/eegdb-storage/pkg/query"
)

type MultiSignalQuery struct {
	StudyID    string
	ChannelIDs []uint16
	StartIndex uint64
	EndIndex   uint64
	Physical   bool
	References []uint16
	MaxSamples int
}

type MultiSignalQueryResult struct {
	StudyID     string                `json:"study_id"`
	StartIndex  uint64                `json:"idx_start"`
	EndIndex    uint64                `json:"idx_end"`
	SampleCount int                   `json:"sample_count"`
	Channels    []query.ChannelResult `json:"channels"`
}

type MultiSignalQueryService interface {
	QuerySignals(ctx context.Context, request MultiSignalQuery) (MultiSignalQueryResult, error)
}

type multiSignalQueryService struct {
	studies StudyMetadataReader
	signals SignalQueryService
}

func NewMultiSignalQueryService(studies StudyMetadataReader, signals SignalQueryService) MultiSignalQueryService {
	return &multiSignalQueryService{studies: studies, signals: signals}
}

func (s *multiSignalQueryService) QuerySignals(ctx context.Context, request MultiSignalQuery) (MultiSignalQueryResult, error) {
	if request.StudyID == "" {
		return MultiSignalQueryResult{}, errdefs.InvalidArgument("study_id is required")
	}
	if len(request.ChannelIDs) == 0 {
		return MultiSignalQueryResult{}, errdefs.InvalidArgument("at least one channel_id is required")
	}
	seen := make(map[uint16]struct{}, len(request.ChannelIDs))
	for _, channelID := range request.ChannelIDs {
		if _, exists := seen[channelID]; exists {
			return MultiSignalQueryResult{}, errdefs.InvalidArgument(fmt.Sprintf("duplicate channel_id %d", channelID))
		}
		seen[channelID] = struct{}{}
	}
	study, err := s.studies.GetStudyMetadata(ctx, request.StudyID)
	if err != nil {
		return MultiSignalQueryResult{}, err
	}
	end := request.EndIndex
	if end == 0 || end == ^uint64(0) && study.EndIndex != 0 {
		end = study.EndIndex
	}
	result := MultiSignalQueryResult{
		StudyID: request.StudyID, StartIndex: request.StartIndex, EndIndex: end,
		Channels: make([]query.ChannelResult, 0, len(request.ChannelIDs)),
	}
	if end == 0 && request.StartIndex == 0 {
		return result, nil
	}
	if end != ^uint64(0) && end <= request.StartIndex {
		return MultiSignalQueryResult{}, errdefs.InvalidArgument("idx_end must be greater than idx_start")
	}
	if end != ^uint64(0) {
		if err := enforceSampleLimit(end-request.StartIndex, len(request.ChannelIDs), request.MaxSamples); err != nil {
			return MultiSignalQueryResult{}, err
		}
	}

	for _, channelID := range request.ChannelIDs {
		signal, err := s.signals.QuerySignal(ctx, SignalQuery{
			StudyID: request.StudyID, ChannelID: channelID,
			UseIndex: true, StartIndex: request.StartIndex, EndIndex: end,
			Physical: request.Physical, References: request.References,
		})
		if err != nil {
			return MultiSignalQueryResult{}, err
		}
		result.Channels = append(result.Channels, signal.ChannelResult)
		result.SampleCount += signal.SampleCount
		if request.MaxSamples > 0 && result.SampleCount > request.MaxSamples {
			return MultiSignalQueryResult{}, &QueryLimitError{Requested: result.SampleCount, Max: request.MaxSamples}
		}
	}
	return result, nil
}
