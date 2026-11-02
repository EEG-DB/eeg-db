package application

import (
	"context"
	"fmt"
	"math"

	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/errdefs"
	querymodel "github.com/eegdb/eegdb-storage/pkg/query"
)

// QueryLimitError reports that an analysis request exceeds its configured
// sample budget.
type QueryLimitError struct {
	Requested int
	Max       int
}

// AnalysisValidationError reports invalid domain parameters independently of
// any transport status code.
type AnalysisValidationError struct {
	Cause error
}

func (e *AnalysisValidationError) Error() string { return e.Cause.Error() }
func (e *AnalysisValidationError) Unwrap() error { return e.Cause }
func (e *AnalysisValidationError) Is(target error) bool {
	return target == errdefs.ErrInvalidArgument
}

func (e *QueryLimitError) Error() string {
	return fmt.Sprintf("query requests %d samples, exceeding query.max_samples=%d", e.Requested, e.Max)
}

func (e *QueryLimitError) Is(target error) bool {
	return target == errdefs.ErrLimitExceeded
}

// EpochQuery contains transport-independent event-window query parameters.
type EpochQuery struct {
	StudyID          string
	Filter           domain.QueryEventsFilter
	PreMS            int64
	PostMS           int64
	Channels         []uint16
	Physical         bool
	References       []uint16
	RejectArtifacts  bool
	IncludeArtifacts bool
	MaxSamples       int
}

// EpochWindow contains one event-aligned signal window.
type EpochWindow struct {
	Event          domain.Event               `json:"event"`
	StartUS        int64                      `json:"start_us"`
	EndUS          int64                      `json:"end_us"`
	StartIndex     uint64                     `json:"idx_start"`
	EndIndex       uint64                     `json:"idx_end"`
	HasArtifact    bool                       `json:"has_artifact"`
	Artifacts      []domain.Event             `json:"artifacts,omitempty"`
	ChannelResults []querymodel.ChannelResult `json:"channels"`
}

// EpochResult is the complete result of an event-window query.
type EpochResult struct {
	StudyID       string        `json:"study_id"`
	Count         int           `json:"count"`
	PreMS         int64         `json:"pre_ms"`
	PostMS        int64         `json:"post_ms"`
	Channels      []uint16      `json:"channels"`
	Physical      bool          `json:"physical"`
	References    []uint16      `json:"references,omitempty"`
	RejectedCount int           `json:"rejected_count"`
	ArtifactAware bool          `json:"artifact_aware"`
	Epochs        []EpochWindow `json:"epochs"`
	TotalSamples  int           `json:"-"`
}

// ERPQuery contains transport-independent ERP aggregation parameters.
type ERPQuery struct {
	StudyID         string
	Filter          domain.QueryEventsFilter
	PreMS           int64
	PostMS          int64
	Channels        []uint16
	Physical        bool
	References      []uint16
	RejectArtifacts bool
	BaselineStartMS *int64
	BaselineEndMS   *int64
	MaxSamples      int
}

// ERPChannel contains aggregate statistics for one channel.
type ERPChannel struct {
	ChannelID   uint16    `json:"channel_id"`
	Count       int       `json:"count"`
	SampleCount int       `json:"sample_count"`
	Mean        []float64 `json:"mean"`
	Std         []float64 `json:"std"`
	SEM         []float64 `json:"sem"`
	Unit        string    `json:"unit,omitempty"`
	DataType    string    `json:"data_type"`
}

// ERPResult is an event-related potential aggregate.
type ERPResult struct {
	StudyID         string       `json:"study_id"`
	Count           int          `json:"count"`
	RejectedCount   int          `json:"rejected_count"`
	PreMS           int64        `json:"pre_ms"`
	PostMS          int64        `json:"post_ms"`
	SampleRate      float64      `json:"sample_rate"`
	TimeAxisMS      []float64    `json:"time_axis_ms"`
	Channels        []ERPChannel `json:"channels"`
	Physical        bool         `json:"physical"`
	References      []uint16     `json:"references,omitempty"`
	BaselineStartMS *int64       `json:"baseline_start_ms,omitempty"`
	BaselineEndMS   *int64       `json:"baseline_end_ms,omitempty"`
}

// AnalysisService executes event-aligned signal analysis use cases.
type AnalysisService interface {
	QueryEpochs(ctx context.Context, query EpochQuery) (EpochResult, error)
	QueryERP(ctx context.Context, query ERPQuery) (ERPResult, error)
	QueryPSD(ctx context.Context, query PSDQuery) (PSDResult, error)
	QueryQualityScores(ctx context.Context, query QualityScoresQuery) (QualityScoresResult, error)
}

type analysisService struct {
	studies StudyMetadataReader
	events  EventService
	signals MultiSignalQueryService
	quality QualityScoreService
}

// NewAnalysisService composes event lookup and signal reads into analysis use
// cases shared by transports.
func NewAnalysisService(studies StudyMetadataReader, events EventService, signals MultiSignalQueryService, quality QualityScoreService) AnalysisService {
	return &analysisService{studies: studies, events: events, signals: signals, quality: quality}
}

func (s *analysisService) QueryEpochs(ctx context.Context, query EpochQuery) (EpochResult, error) {
	study, err := s.studies.GetStudyMetadata(ctx, query.StudyID)
	if err != nil {
		return EpochResult{}, err
	}
	query.Channels, err = resolveAnalysisChannels(study, query.Channels, false)
	if err != nil {
		return EpochResult{}, &AnalysisValidationError{Cause: err}
	}
	artifactAware := query.RejectArtifacts || query.IncludeArtifacts
	result := EpochResult{
		StudyID: query.StudyID, PreMS: query.PreMS, PostMS: query.PostMS,
		Channels: query.Channels, Physical: query.Physical, References: query.References,
		ArtifactAware: artifactAware,
	}
	sampleRate, err := CommonSampleRate(study, query.Channels)
	if err != nil {
		return EpochResult{}, &AnalysisValidationError{Cause: err}
	}
	events, err := s.events.QueryEvents(ctx, query.StudyID, query.Filter)
	if err != nil || len(events) == 0 {
		return result, err
	}
	artifacts, err := s.artifacts(ctx, query.StudyID, artifactAware)
	if err != nil {
		return EpochResult{}, err
	}

	result.Epochs = make([]EpochWindow, 0, len(events))
	preUS, postUS := query.PreMS*1000, query.PostMS*1000
	for _, event := range events {
		startUS, endUS := event.Onset-preUS, event.Onset+postUS
		if startUS < 0 {
			startUS = 0
		}
		matches := OverlappingArtifacts(artifacts, startUS, endUS)
		if query.RejectArtifacts && len(matches) > 0 {
			result.RejectedCount++
			continue
		}
		startIndex, endIndex := EpochIndexRange(study, startUS, endUS, sampleRate)
		if endIndex <= startIndex {
			continue
		}
		if err := enforceSampleLimit(endIndex-startIndex, len(query.Channels), query.MaxSamples); err != nil {
			return EpochResult{}, err
		}
		signalResult, err := s.signals.QuerySignals(ctx, MultiSignalQuery{
			StudyID: query.StudyID, ChannelIDs: query.Channels,
			StartIndex: startIndex, EndIndex: endIndex,
			Physical: query.Physical, References: query.References,
			MaxSamples: query.MaxSamples,
		})
		if err != nil {
			return EpochResult{}, err
		}
		channels := signalResult.Channels
		for _, channel := range channels {
			result.TotalSamples += channel.SampleCount
		}
		if query.MaxSamples > 0 && result.TotalSamples > query.MaxSamples {
			return EpochResult{}, &QueryLimitError{Requested: result.TotalSamples, Max: query.MaxSamples}
		}
		result.Epochs = append(result.Epochs, EpochWindow{
			Event: event, StartUS: startUS, EndUS: endUS, StartIndex: startIndex, EndIndex: endIndex,
			HasArtifact: len(matches) > 0, Artifacts: matches, ChannelResults: channels,
		})
	}
	result.Count = len(result.Epochs)
	return result, nil
}

func (s *analysisService) QueryERP(ctx context.Context, query ERPQuery) (ERPResult, error) {
	study, err := s.studies.GetStudyMetadata(ctx, query.StudyID)
	if err != nil {
		return ERPResult{}, err
	}
	query.Channels, err = resolveAnalysisChannels(study, query.Channels, false)
	if err != nil {
		return ERPResult{}, &AnalysisValidationError{Cause: err}
	}
	sampleRate, err := CommonSampleRate(study, query.Channels)
	if err != nil {
		return ERPResult{}, &AnalysisValidationError{Cause: err}
	}
	expectedSamples := int(float64(query.PreMS+query.PostMS) * sampleRate / 1000)
	if expectedSamples <= 0 {
		return ERPResult{}, &AnalysisValidationError{Cause: fmt.Errorf("ERP window has no samples")}
	}
	if err := enforceSampleLimit(uint64(expectedSamples), len(query.Channels), query.MaxSamples); err != nil {
		return ERPResult{}, err
	}
	events, err := s.events.QueryEvents(ctx, query.StudyID, query.Filter)
	if err != nil {
		return ERPResult{}, err
	}
	artifacts, err := s.artifacts(ctx, query.StudyID, query.RejectArtifacts)
	if err != nil {
		return ERPResult{}, err
	}

	sums := make(map[uint16][]float64, len(query.Channels))
	sumSquares := make(map[uint16][]float64, len(query.Channels))
	counts := make(map[uint16]int, len(query.Channels))
	meta := make(map[uint16]querymodel.ChannelResult, len(query.Channels))
	for _, channelID := range query.Channels {
		sums[channelID] = make([]float64, expectedSamples)
		sumSquares[channelID] = make([]float64, expectedSamples)
	}

	accepted, rejected := 0, 0
	preUS, postUS := query.PreMS*1000, query.PostMS*1000
	for _, event := range events {
		startUS, endUS := event.Onset-preUS, event.Onset+postUS
		if startUS < 0 {
			startUS = 0
		}
		if query.RejectArtifacts && len(OverlappingArtifacts(artifacts, startUS, endUS)) > 0 {
			rejected++
			continue
		}
		startIndex, endIndex := EpochIndexRange(study, startUS, endUS, sampleRate)
		if int(endIndex-startIndex) != expectedSamples {
			continue
		}
		signalResult, err := s.signals.QuerySignals(ctx, MultiSignalQuery{
			StudyID: query.StudyID, ChannelIDs: query.Channels,
			StartIndex: startIndex, EndIndex: endIndex,
			Physical: query.Physical, References: query.References,
			MaxSamples: query.MaxSamples,
		})
		if err != nil {
			return ERPResult{}, err
		}
		channels := signalResult.Channels
		for _, channel := range channels {
			values, err := ChannelSamplesAsFloat64(channel)
			if err != nil {
				return ERPResult{}, err
			}
			if len(values) != expectedSamples {
				continue
			}
			ApplyBaseline(values, query.BaselineStartMS, query.BaselineEndMS, query.PreMS, sampleRate)
			for i, value := range values {
				sums[channel.ChannelID][i] += value
				sumSquares[channel.ChannelID][i] += value * value
			}
			counts[channel.ChannelID]++
			meta[channel.ChannelID] = channel
		}
		accepted++
	}

	channels := make([]ERPChannel, 0, len(query.Channels))
	for _, channelID := range query.Channels {
		mean := sums[channelID]
		std := make([]float64, len(mean))
		sem := make([]float64, len(mean))
		count := counts[channelID]
		if count > 0 {
			for i := range mean {
				mean[i] /= float64(count)
				if count > 1 {
					variance := (sumSquares[channelID][i] - float64(count)*mean[i]*mean[i]) / float64(count-1)
					if variance < 0 && variance > -1e-9 {
						variance = 0
					}
					if variance > 0 {
						std[i] = math.Sqrt(variance)
						sem[i] = std[i] / math.Sqrt(float64(count))
					}
				}
			}
		}
		channelMeta := meta[channelID]
		channels = append(channels, ERPChannel{
			ChannelID: channelID, Count: count, SampleCount: len(mean),
			Mean: mean, Std: std, SEM: sem, Unit: channelMeta.Unit,
			DataType: firstValue(channelMeta.DataType, "float64"),
		})
	}
	return ERPResult{
		StudyID: query.StudyID, Count: accepted, RejectedCount: rejected,
		PreMS: query.PreMS, PostMS: query.PostMS, SampleRate: sampleRate,
		TimeAxisMS: ERPTimeAxis(query.PreMS, expectedSamples, sampleRate), Channels: channels,
		Physical: query.Physical, References: query.References,
		BaselineStartMS: query.BaselineStartMS, BaselineEndMS: query.BaselineEndMS,
	}, nil
}

func (s *analysisService) artifacts(ctx context.Context, studyID string, enabled bool) ([]domain.Event, error) {
	if !enabled {
		return nil, nil
	}
	return s.events.QueryEvents(ctx, studyID, domain.QueryEventsFilter{Type: domain.EventTypeArtifact})
}

func enforceSampleLimit(width uint64, channels, maxSamples int) error {
	if maxSamples <= 0 || channels <= 0 || width == 0 {
		return nil
	}
	maxPerChannel := uint64(maxSamples) / uint64(channels)
	if width <= maxPerChannel {
		return nil
	}
	requested := width * uint64(channels)
	if requested > uint64(^uint(0)>>1) {
		requested = uint64(^uint(0) >> 1)
	}
	return &QueryLimitError{Requested: int(requested), Max: maxSamples}
}
