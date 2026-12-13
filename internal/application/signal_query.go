package application

import (
	"context"
	"fmt"

	domain "github.com/eegdb/eegdb-storage"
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
	studies StudyService
	signals SignalReadService
}

func NewSignalQueryService(studies StudyService, signals SignalReadService) SignalQueryService {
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
	if !request.UseIndex && request.StartTimeUS == 0 && request.EndTimeUS == 0 {
		start, end = study.StartIndex, study.EndIndex
		if end == 0 {
			end = ^uint64(0)
		}
	}
	if request.Downsample > 0 {
		if len(request.References) > 0 || channel.DataType != domain.DataTypeADC_RAW_INT16 {
			return SignalQueryResult{}, domain.InvalidArgument("downsample supports only non-referenced int16 channels")
		}
		if request.DownsampleMethod == "" {
			request.DownsampleMethod = "mean"
		}
		values, rate, err := s.signals.QueryChannelDownsample(
			ctx, request.StudyID, request.ChannelID, start, end, request.Downsample, request.DownsampleMethod,
		)
		return SignalQueryResult{
			ChannelResult:    domain.ChannelResult{ChannelID: request.ChannelID, SampleCount: len(values), DataType: "int16", Samples: domain.Int16Values(values)},
			DownsampleFactor: request.Downsample, EffectiveSampleRate: rate,
		}, err
	}
	result, err := s.queryNative(ctx, study, channel, request, start, end)
	return SignalQueryResult{ChannelResult: result}, err
}

func (s *signalQueryService) queryNative(
	ctx context.Context,
	study *domain.StudyMetadata,
	channel domain.ChannelDef,
	request SignalQuery,
	start, end uint64,
) (domain.ChannelResult, error) {
	if len(request.References) > 0 {
		if channel.DataType != domain.DataTypeADC_RAW_INT16 {
			return domain.ChannelResult{}, domain.InvalidArgument("reference is only supported for int16 channels")
		}
		var values []float64
		var unit string
		var err error
		if request.UseIndex || request.StartTimeUS == 0 && request.EndTimeUS == 0 {
			values, unit, err = s.signals.QueryChannelRereferenceByIndex(ctx, request.StudyID, request.ChannelID, request.References, start, end)
		} else {
			values, unit, err = s.signals.QueryChannelRereferenceRange(ctx, request.StudyID, request.ChannelID, request.References, request.StartTimeUS, request.EndTimeUS)
		}
		return domain.ChannelResult{ChannelID: request.ChannelID, SampleCount: len(values), DataType: "rereferenced", Unit: unit, References: request.References, Samples: domain.Float64Values(values)}, err
	}
	return s.queryUnreferenced(ctx, study, channel, request, start, end)
}

func (s *signalQueryService) queryUnreferenced(ctx context.Context, study *domain.StudyMetadata, channel domain.ChannelDef, request SignalQuery, start, end uint64) (domain.ChannelResult, error) {
	full := !request.UseIndex && request.StartTimeUS == 0 && request.EndTimeUS == 0
	var batch domain.SampleBatch
	var err error
	switch channel.DataType {
	case domain.DataTypeADC_RAW_INT24:
		if request.UseIndex || full {
			batch.Int24, err = s.signals.QueryChannelInt24ByIndex(ctx, request.StudyID, request.ChannelID, start, end)
		} else {
			batch.Int24, err = s.signals.QueryChannelInt24Range(ctx, request.StudyID, request.ChannelID, request.StartTimeUS, request.EndTimeUS)
		}
	case domain.DataTypeFLOAT32:
		if request.UseIndex || full {
			batch.Float32, err = s.signals.QueryChannelFloat32ByIndex(ctx, request.StudyID, request.ChannelID, start, end)
		} else {
			batch.Float32, err = s.signals.QueryChannelFloat32Range(ctx, request.StudyID, request.ChannelID, request.StartTimeUS, request.EndTimeUS)
		}
	case domain.DataTypeFLOAT64:
		if request.UseIndex || full {
			batch.Float64, err = s.signals.QueryChannelFloat64ByIndex(ctx, request.StudyID, request.ChannelID, start, end)
		} else {
			batch.Float64, err = s.signals.QueryChannelFloat64Range(ctx, request.StudyID, request.ChannelID, request.StartTimeUS, request.EndTimeUS)
		}
	case domain.DataTypeINT64:
		if request.UseIndex || full {
			batch.Int64, err = s.signals.QueryChannelInt64ByIndex(ctx, request.StudyID, request.ChannelID, start, end)
		} else {
			batch.Int64, err = s.signals.QueryChannelInt64Range(ctx, request.StudyID, request.ChannelID, request.StartTimeUS, request.EndTimeUS)
		}
	default:
		if request.UseIndex || full {
			batch.Int16, err = s.signals.QueryChannelByIndex(ctx, request.StudyID, request.ChannelID, start, end)
		} else {
			batch.Int16, err = s.signals.QueryChannelRange(ctx, request.StudyID, request.ChannelID, request.StartTimeUS, request.EndTimeUS)
		}
	}
	return nativeChannelResult(channel, batch, request.Physical), err
}

// Metadata supplies the type even when storage omits an empty channel.
func nativeChannelResult(channel domain.ChannelDef, batch domain.SampleBatch, physical bool) domain.ChannelResult {
	result := domain.ChannelResult{ChannelID: channel.ChannelID, Unit: channel.Unit}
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
		if physical {
			lo, hi := channel.PhysicalMin, channel.PhysicalMax
			if lo == hi {
				lo, hi = -500, 500
			}
			result.DataType, result.Unit = "physical", channelUnit(channel, true)
			result.Samples = domain.Float64Values(domain.Int16SamplesToPhysical(batch.Int16, lo, hi))
		} else {
			result.DataType, result.Samples = "int16", domain.Int16Values(batch.Int16)
		}
	}
	return result
}
