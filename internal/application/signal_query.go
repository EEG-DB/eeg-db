package application

import (
	"context"
	"fmt"

	domain "github.com/EEG-DB/eegdb-storage"
)

// SignalQuery describes one protocol-independent channel read.
type SignalQuery struct {
	StudyID          string
	ChannelID        uint16
	UseIndex         bool
	StartIndex       uint64
	EndIndex         uint64
	StartTimeUS      int64
	EndTimeUS        int64
	Physical         bool
	References       []uint16
	Downsample       int
	DownsampleMethod string
	MaxSamples       int
	MaxReadSamples   int
}

type SignalQueryResult struct {
	domain.ChannelResult
	DownsampleFactor    int     `json:"downsample_factor,omitempty"`
	EffectiveSampleRate float64 `json:"effective_sample_rate,omitempty"`
}

// SignalQueryService resolves storage type, range, and transforms for a read.
type SignalQueryService interface {
	QuerySignal(ctx context.Context, request SignalQuery) (SignalQueryResult, error)
}

type signalQueryService struct {
	studies StudyMetadataReader
	signals BatchSignalReader
}

func NewSignalQueryService(studies StudyMetadataReader, signals BatchSignalReader) SignalQueryService {
	return &signalQueryService{studies: studies, signals: signals}
}

func (s *signalQueryService) QuerySignal(ctx context.Context, request SignalQuery) (SignalQueryResult, error) {
	study, err := s.studies.GetStudyMetadata(ctx, request.StudyID)
	if err != nil {
		return SignalQueryResult{}, err
	}
	channel, ok := FindChannel(study, request.ChannelID)
	if !ok {
		return SignalQueryResult{}, domain.NotFound("channel", fmt.Sprintf("%s/%d", request.StudyID, request.ChannelID))
	}
	start, end := request.StartIndex, request.EndIndex
	if !request.UseIndex {
		start, end = 0, ^uint64(0)
		if request.StartTimeUS != 0 || request.EndTimeUS != 0 {
			if request.EndTimeUS == 0 {
				start, err = channel.IndexAtOrAfter(request.StartTimeUS)
			} else {
				start, end, err = channel.TimeRange(request.StartTimeUS, request.EndTimeUS)
			}
			if err != nil {
				return SignalQueryResult{}, domain.InvalidArgument(err.Error())
			}
		}
	} else if end == 0 {
		end = ^uint64(0)
	}
	if end < start {
		return SignalQueryResult{}, domain.InvalidArgument("invalid index interval")
	}
	if request.Downsample > 0 && (len(request.References) > 0 || channel.DataType != domain.DataTypeADC_RAW_INT16) {
		return SignalQueryResult{}, domain.InvalidArgument("downsample supports only non-referenced int16 channels")
	}
	// Resolve an open interval against live coverage before budgeting it.
	// Pin the read to that end so concurrent appends cannot escape the budget.
	if end == ^uint64(0) && (request.MaxSamples > 0 || request.MaxReadSamples > 0) {
		end, err = signalEnd(ctx, s.studies, study, []uint16{channel.ChannelID})
		if err != nil {
			return SignalQueryResult{}, err
		}
		end = max(start, end)
	}
	span := domain.IndexRange{Start: start, End: end}
	ranges := map[uint16]domain.IndexRange{channel.ChannelID: span}
	refs := make([]domain.ChannelDef, 0, len(request.References))
	for _, id := range request.References {
		ch, ok := FindChannel(study, id)
		if !ok {
			return SignalQueryResult{}, domain.NotFound("reference channel", fmt.Sprint(id))
		}
		refs = append(refs, ch)
		ranges[id] = span
	}
	// Partial trailing groups do not produce an output sample.
	width := end - start
	output := width / uint64(max(1, request.Downsample))
	if err := enforceSampleLimit(output, 1, request.MaxSamples); err != nil {
		return SignalQueryResult{}, err
	}
	if request.MaxReadSamples > 0 && width > uint64(request.MaxReadSamples)/uint64(len(ranges)) {
		return SignalQueryResult{}, fmt.Errorf("%w: raw signal window exceeds query.max_read_samples=%d", domain.ErrLimitExceeded, request.MaxReadSamples)
	}
	batches := make(map[uint16]domain.SampleBatch)
	if end > start {
		batches, err = s.signals.QueryChannelsByIndex(ctx, request.StudyID, ranges)
		if err != nil {
			return SignalQueryResult{}, err
		}
	}
	var result SignalQueryResult
	if request.Downsample > 0 {
		b := batches[channel.ChannelID]
		if len(b.Spans) > 1 || len(b.Spans) == 1 && b.Spans[0].Start != start {
			return result, domain.InvalidArgument("cannot downsample across signal gaps")
		}
		if request.DownsampleMethod == "" {
			request.DownsampleMethod = "mean"
		}
		b.Int16, err = domain.DownsampleInt16(b.Int16, request.Downsample, request.DownsampleMethod)
		if err != nil {
			return result, domain.InvalidArgument(err.Error())
		}
		// Only complete groups contribute. Spans describe original input positions.
		if len(b.Int16) == 0 {
			b.Spans = nil
		} else {
			b.Spans = []domain.IndexRange{{Start: start, End: start + uint64(len(b.Int16)*request.Downsample)}}
		}
		batches = map[uint16]domain.SampleBatch{channel.ChannelID: b}
		result.DownsampleFactor = request.Downsample
		result.EffectiveSampleRate = channel.SampleRate / float64(request.Downsample)
	}
	result.ChannelResult, err = channelResult(channel, batches, request.Physical, refs, request.References, start)
	if err == nil && request.MaxSamples > 0 && result.SampleCount > request.MaxSamples {
		return SignalQueryResult{}, &QueryLimitError{Requested: result.SampleCount, Max: request.MaxSamples}
	}
	return result, err
}

func channelResult(channel domain.ChannelDef, batches map[uint16]domain.SampleBatch, physical bool, refs []domain.ChannelDef, ids []uint16, start uint64) (domain.ChannelResult, error) {
	batch := batches[channel.ChannelID]
	result := domain.ChannelResult{ChannelID: channel.ChannelID, Unit: channel.Unit, Spans: batch.Spans}
	if len(refs) > 0 {
		v, spans, err := channel.Rereference(refs, batches, start)
		if err != nil {
			return result, domain.InvalidArgument(err.Error())
		}
		result.DataType, result.Unit, result.References = "rereferenced", channelUnit(channel, true), ids
		result.Samples, result.SampleCount, result.Spans = domain.Float64Values(v), len(v), spans
		return result, nil
	}
	if physical && (channel.DataType == domain.DataTypeADC_RAW_INT16 || channel.DataType == domain.DataTypeADC_RAW_INT24) {
		v, err := channel.PhysicalValues(batch)
		if err != nil {
			return result, domain.InvalidArgument(err.Error())
		}
		result.DataType, result.Unit = "physical", channelUnit(channel, true)
		result.Samples, result.SampleCount = domain.Float64Values(v), len(v)
		return result, nil
	}
	switch channel.DataType {
	case domain.DataTypeADC_RAW_INT24:
		result.DataType, result.Samples, result.SampleCount = "int24", domain.Int24Values(batch.Int24), len(batch.Int24)
	case domain.DataTypeFLOAT32:
		result.DataType, result.Samples, result.SampleCount = "float32", domain.Float32Values(batch.Float32), len(batch.Float32)
	case domain.DataTypeFLOAT64:
		result.DataType, result.Samples, result.SampleCount = "float64", domain.Float64Values(batch.Float64), len(batch.Float64)
	case domain.DataTypeINT64:
		result.DataType, result.Samples, result.SampleCount = "int64", domain.Int64Values(batch.Int64), len(batch.Int64)
	default:
		result.SampleCount = len(batch.Int16)
		result.DataType, result.Samples = "int16", domain.Int16Values(batch.Int16)
	}
	return result, nil
}
