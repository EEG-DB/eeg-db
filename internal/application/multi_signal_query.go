package application

import (
	"context"
	"fmt"

	storageapi "github.com/eegdb/eegdb-storage"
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
	StudyID     string                     `json:"study_id"`
	StartIndex  uint64                     `json:"idx_start"`
	EndIndex    uint64                     `json:"idx_end"`
	SampleCount int                        `json:"sample_count"`
	Channels    []storageapi.ChannelResult `json:"channels"`
}

type MultiSignalQueryService interface {
	QuerySignals(ctx context.Context, request MultiSignalQuery) (MultiSignalQueryResult, error)
}

type BatchSignalReader interface {
	QueryChannelsByIndex(context.Context, string, map[uint16]storageapi.IndexRange) (map[uint16]storageapi.SampleBatch, error)
}

type multiSignalQueryService struct {
	studies StudyMetadataReader
	signals BatchSignalReader
}

func NewMultiSignalQueryService(studies StudyMetadataReader, signals BatchSignalReader) MultiSignalQueryService {
	return &multiSignalQueryService{studies: studies, signals: signals}
}

func (s *multiSignalQueryService) QuerySignals(ctx context.Context, request MultiSignalQuery) (MultiSignalQueryResult, error) {
	if request.StudyID == "" {
		return MultiSignalQueryResult{}, storageapi.InvalidArgument("study_id is required")
	}
	if len(request.ChannelIDs) == 0 {
		return MultiSignalQueryResult{}, storageapi.InvalidArgument("at least one channel_id is required")
	}
	seen := make(map[uint16]struct{}, len(request.ChannelIDs))
	for _, channelID := range request.ChannelIDs {
		if _, exists := seen[channelID]; exists {
			return MultiSignalQueryResult{}, storageapi.InvalidArgument(fmt.Sprintf("duplicate channel_id %d", channelID))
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
		Channels: make([]storageapi.ChannelResult, 0, len(request.ChannelIDs)),
	}
	if end == 0 && request.StartIndex == 0 {
		return result, nil
	}
	if end != ^uint64(0) && end <= request.StartIndex {
		return MultiSignalQueryResult{}, storageapi.InvalidArgument("idx_end must be greater than idx_start")
	}
	if end != ^uint64(0) {
		if err := enforceSampleLimit(end-request.StartIndex, len(request.ChannelIDs), request.MaxSamples); err != nil {
			return MultiSignalQueryResult{}, err
		}
	}

	defs := make(map[uint16]storageapi.ChannelDef, len(study.Channels))
	for _, ch := range study.Channels {
		defs[ch.ChannelID] = ch
	}
	span := storageapi.IndexRange{Start: request.StartIndex, End: end}
	ranges := make(map[uint16]storageapi.IndexRange, len(request.ChannelIDs)+len(request.References))
	for _, id := range request.ChannelIDs {
		ch, ok := defs[id]
		if !ok {
			return MultiSignalQueryResult{}, storageapi.NotFound("channel", fmt.Sprintf("%s/%d", request.StudyID, id))
		}
		if len(request.References) > 0 && ch.DataType != storageapi.DataTypeADC_RAW_INT16 {
			return MultiSignalQueryResult{}, storageapi.InvalidArgument("reference is only supported for int16 channels")
		}
		ranges[id] = span
	}
	for _, id := range request.References {
		ch, ok := defs[id]
		if !ok {
			return MultiSignalQueryResult{}, storageapi.NotFound("reference channel", fmt.Sprintf("%s/%d", request.StudyID, id))
		}
		if ch.DataType != storageapi.DataTypeADC_RAW_INT16 {
			return MultiSignalQueryResult{}, storageapi.InvalidArgument(fmt.Sprintf("rereference requires int16 reference channel %d", id))
		}
		ranges[id] = span
	}
	batches, err := s.signals.QueryChannelsByIndex(ctx, request.StudyID, ranges)
	if err != nil {
		return MultiSignalQueryResult{}, err
	}
	// Reference channels can also be targets. Keep the raw samples intact
	// and compute the shared mean once in the original reference order.
	var mean []float64
	for i, id := range request.References {
		if err := ctx.Err(); err != nil {
			return MultiSignalQueryResult{}, err
		}
		ch := defs[id]
		v := storageapi.Int16SamplesToPhysical(batches[id].Int16, ch.PhysicalMin, ch.PhysicalMax)
		if i == 0 {
			mean = v
			continue
		}
		mean = mean[:min(len(mean), len(v))]
		for j := range mean {
			mean[j] += v[j]
		}
	}
	for i := range mean {
		mean[i] /= float64(len(request.References))
	}
	for _, id := range request.ChannelIDs {
		if err := ctx.Err(); err != nil {
			return MultiSignalQueryResult{}, err
		}
		ch := defs[id]
		var signal storageapi.ChannelResult
		if len(request.References) == 0 {
			signal = nativeChannelResult(ch, batches[id], request.Physical)
		} else {
			raw := batches[id].Int16
			v := storageapi.Int16SamplesToPhysical(raw[:min(len(raw), len(mean))], ch.PhysicalMin, ch.PhysicalMax)
			for i := range v {
				v[i] -= mean[i]
			}
			signal = storageapi.ChannelResult{ChannelID: id, DataType: "rereferenced", Unit: channelUnit(ch, true), References: request.References, Samples: storageapi.Float64Values(v), SampleCount: len(v)}
		}
		result.Channels = append(result.Channels, signal)
		result.SampleCount += signal.SampleCount
		if request.MaxSamples > 0 && result.SampleCount > request.MaxSamples {
			return MultiSignalQueryResult{}, &QueryLimitError{Requested: result.SampleCount, Max: request.MaxSamples}
		}
	}
	return result, nil
}
