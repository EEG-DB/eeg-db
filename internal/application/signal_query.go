package application

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/errdefs"
	"github.com/eegdb/eegdb-storage/pkg/query"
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
	query.ChannelResult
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
		return SignalQueryResult{}, errdefs.NotFound("channel", fmt.Sprintf("%s/%d", request.StudyID, request.ChannelID))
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
			return SignalQueryResult{}, errdefs.InvalidArgument("downsample supports only non-referenced int16 channels")
		}
		if request.DownsampleMethod == "" {
			request.DownsampleMethod = "mean"
		}
		values, rate, err := s.signals.QueryChannelDownsample(
			ctx, request.StudyID, request.ChannelID, start, end, request.Downsample, request.DownsampleMethod,
		)
		return SignalQueryResult{
			ChannelResult:    query.ChannelResult{ChannelID: request.ChannelID, SampleCount: len(values), DataType: "int16", Samples: query.Int16Values(values)},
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
) (query.ChannelResult, error) {
	if len(request.References) > 0 {
		if channel.DataType != domain.DataTypeADC_RAW_INT16 {
			return query.ChannelResult{}, errdefs.InvalidArgument("reference is only supported for int16 channels")
		}
		var values []float64
		var unit string
		var err error
		if request.UseIndex || request.StartTimeUS == 0 && request.EndTimeUS == 0 {
			values, unit, err = s.signals.QueryChannelRereferenceByIndex(ctx, request.StudyID, request.ChannelID, request.References, start, end)
		} else {
			values, unit, err = s.signals.QueryChannelRereferenceRange(ctx, request.StudyID, request.ChannelID, request.References, request.StartTimeUS, request.EndTimeUS)
		}
		return query.ChannelResult{ChannelID: request.ChannelID, SampleCount: len(values), DataType: "rereferenced", Unit: unit, References: request.References, Samples: query.Float64Values(values)}, err
	}
	return s.queryUnreferenced(ctx, study, channel, request, start, end)
}

func (s *signalQueryService) queryUnreferenced(ctx context.Context, study *domain.StudyMetadata, channel domain.ChannelDef, request SignalQuery, start, end uint64) (query.ChannelResult, error) {
	result := query.ChannelResult{ChannelID: request.ChannelID}
	full := !request.UseIndex && request.StartTimeUS == 0 && request.EndTimeUS == 0
	switch channel.DataType {
	case domain.DataTypeADC_RAW_INT24:
		var values []int32
		var err error
		if request.UseIndex || full {
			values, err = s.signals.QueryChannelInt24ByIndex(ctx, request.StudyID, request.ChannelID, start, end)
		} else {
			values, err = s.signals.QueryChannelInt24Range(ctx, request.StudyID, request.ChannelID, request.StartTimeUS, request.EndTimeUS)
		}
		result.DataType, result.Samples, result.SampleCount = "int24", query.Int24Values(values), len(values)
		return result, err
	case domain.DataTypeFLOAT32:
		var values []float32
		var err error
		if request.UseIndex || full {
			values, err = s.signals.QueryChannelFloat32ByIndex(ctx, request.StudyID, request.ChannelID, start, end)
		} else {
			values, err = s.signals.QueryChannelFloat32Range(ctx, request.StudyID, request.ChannelID, request.StartTimeUS, request.EndTimeUS)
		}
		result.DataType, result.Samples, result.SampleCount = "float32", query.Float32Values(values), len(values)
		return result, err
	case domain.DataTypeFLOAT64:
		var values []float64
		var err error
		if request.UseIndex || full {
			values, err = s.signals.QueryChannelFloat64ByIndex(ctx, request.StudyID, request.ChannelID, start, end)
		} else {
			values, err = s.signals.QueryChannelFloat64Range(ctx, request.StudyID, request.ChannelID, request.StartTimeUS, request.EndTimeUS)
		}
		result.DataType, result.Samples, result.SampleCount = "float64", query.Float64Values(values), len(values)
		return result, err
	case domain.DataTypeINT64:
		var values []int64
		var err error
		if request.UseIndex || full {
			values, err = s.signals.QueryChannelInt64ByIndex(ctx, request.StudyID, request.ChannelID, start, end)
		} else {
			values, err = s.signals.QueryChannelInt64Range(ctx, request.StudyID, request.ChannelID, request.StartTimeUS, request.EndTimeUS)
		}
		result.DataType, result.Samples, result.SampleCount = "int64", query.Int64Values(values), len(values)
		return result, err
	default:
		var values []int16
		var err error
		if request.UseIndex || full {
			values, err = s.signals.QueryChannelByIndex(ctx, request.StudyID, request.ChannelID, start, end)
		} else {
			values, err = s.signals.QueryChannelRange(ctx, request.StudyID, request.ChannelID, request.StartTimeUS, request.EndTimeUS)
		}
		if request.Physical {
			physMin, physMax := channel.PhysicalMin, channel.PhysicalMax
			if physMin == physMax {
				physMin, physMax = -500, 500
			}
			physical := domain.Int16SamplesToPhysical(values, physMin, physMax)
			unit := channel.Unit
			if unit == "" {
				unit = "uV"
			}
			result.DataType, result.Unit, result.Samples, result.SampleCount = "physical", unit, query.Float64Values(physical), len(physical)
		} else {
			result.DataType, result.Samples, result.SampleCount = "int16", query.Int16Values(values), len(values)
		}
		return result, err
	}
}
