package application

import (
	"context"
	"fmt"
	"math"

	domain "github.com/EEG-DB/eegdb-storage"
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
	return target == domain.ErrInvalidArgument
}

func (e *QueryLimitError) Error() string {
	return fmt.Sprintf("query requests %d samples, exceeding query.max_samples=%d", e.Requested, e.Max)
}

func (e *QueryLimitError) Is(target error) bool {
	return target == domain.ErrLimitExceeded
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
	Event          domain.Event           `json:"event"`
	StartUS        int64                  `json:"start_us"`
	EndUS          int64                  `json:"end_us"`
	StartIndex     uint64                 `json:"idx_start"`
	EndIndex       uint64                 `json:"idx_end"`
	HasArtifact    bool                   `json:"has_artifact"`
	Artifacts      []domain.Event         `json:"artifacts,omitempty"`
	ChannelResults []domain.ChannelResult `json:"channels"`
}

// EpochResult is the complete result of an event-window query.
type EpochResult struct {
	WindowCounts
	SampleRate float64 `json:"sample_rate"`
	PreSamples int     `json:"pre_samples"`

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
	WindowCounts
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
		return EpochResult{}, err
	}
	if err := validateReferences(study, query.References); err != nil {
		return EpochResult{}, err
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
	pre, post := windowSamples(query.PreMS, query.PostMS, sampleRate)
	if pre < 0 || post < 0 || pre+post <= 0 {
		return EpochResult{}, domain.InvalidArgument("invalid epoch window")
	}
	result.SampleRate, result.PreSamples = sampleRate, pre
	result.Epochs = []EpochWindow{}
	events, err := s.events.QueryEvents(ctx, query.StudyID, query.Filter)
	if err != nil || len(events) == 0 {
		return result, err
	}
	artifacts, err := s.artifacts(ctx, query.StudyID, artifactAware)
	if err != nil {
		return EpochResult{}, err
	}

	result.CandidateCount = len(events)
	plan := windowPlan{study: study, query: query, sampleRate: sampleRate, pre: pre, post: post, artifacts: artifacts}
	result.RejectedCount, err = plan.visit(ctx, s.signals, events, &result.WindowCounts, func(window EpochWindow) error {
		for _, channel := range window.ChannelResults {
			result.TotalSamples += channel.SampleCount
		}
		if query.MaxSamples > 0 && result.TotalSamples > query.MaxSamples {
			return &QueryLimitError{Requested: result.TotalSamples, Max: query.MaxSamples}
		}
		result.Epochs = append(result.Epochs, window)
		return nil
	})
	if err != nil {
		return EpochResult{}, err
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
		return ERPResult{}, err
	}
	if err := validateReferences(study, query.References); err != nil {
		return ERPResult{}, err
	}
	sampleRate, err := CommonSampleRate(study, query.Channels)
	if err != nil {
		return ERPResult{}, &AnalysisValidationError{Cause: err}
	}
	pre, post := windowSamples(query.PreMS, query.PostMS, sampleRate)
	expectedSamples := pre + post
	if pre < 0 || post < 0 || expectedSamples <= 0 {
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

	means := make(map[uint16][]float64, len(query.Channels))
	m2 := make(map[uint16][]float64, len(query.Channels))
	counts := make(map[uint16]int, len(query.Channels))
	meta := make(map[uint16]domain.ChannelResult, len(query.Channels))
	for _, channelID := range query.Channels {
		means[channelID] = make([]float64, expectedSamples)
		m2[channelID] = make([]float64, expectedSamples)
	}

	accepted := 0
	stats := WindowCounts{CandidateCount: len(events)}
	plan := windowPlan{study: study, sampleRate: sampleRate, pre: pre, post: post, artifacts: artifacts, query: EpochQuery{
		StudyID: query.StudyID, Channels: query.Channels, References: query.References, Physical: query.Physical,
		PreMS: query.PreMS, PostMS: query.PostMS, MaxSamples: query.MaxSamples, RejectArtifacts: query.RejectArtifacts,
	}}
	rejected, err := plan.visit(ctx, s.signals, events, &stats, func(window EpochWindow) error {
		for _, channel := range window.ChannelResults {
			values, err := ChannelSamplesAsFloat64(channel)
			if err != nil {
				return err
			}
			ApplyBaseline(values, query.BaselineStartMS, query.BaselineEndMS, query.PreMS, sampleRate)
			// Welford's update avoids cancellation when a small signal rides on a large offset.
			counts[channel.ChannelID]++
			n := float64(counts[channel.ChannelID])
			mean, moment := means[channel.ChannelID], m2[channel.ChannelID]
			for i, value := range values {
				delta := value - mean[i]
				mean[i] += delta / n
				moment[i] += delta * (value - mean[i])
			}
			meta[channel.ChannelID] = channel
		}
		accepted++
		return nil
	})
	if err != nil {
		return ERPResult{}, err
	}

	channels := make([]ERPChannel, 0, len(query.Channels))
	for _, channelID := range query.Channels {
		mean := means[channelID]
		if accepted == 0 {
			mean = mean[:0]
		}
		std := make([]float64, len(mean))
		sem := make([]float64, len(mean))
		count := counts[channelID]
		if count > 1 {
			rootN := math.Sqrt(float64(count))
			for i, moment := range m2[channelID] {
				std[i] = math.Sqrt(moment / float64(count-1))
				sem[i] = std[i] / rootN
			}
		}
		channelMeta := meta[channelID]
		channels = append(channels, ERPChannel{
			ChannelID: channelID, Count: count, SampleCount: len(mean),
			Mean: mean, Std: std, SEM: sem, Unit: channelMeta.Unit,
			DataType: firstValue(channelMeta.DataType, "float64"),
		})
	}
	if accepted == 0 {
		expectedSamples = 0
	}
	return ERPResult{WindowCounts: stats,
		StudyID: query.StudyID, Count: accepted, RejectedCount: rejected,
		PreMS: query.PreMS, PostMS: query.PostMS, SampleRate: sampleRate,
		TimeAxisMS: ERPTimeAxis(query.PreMS, expectedSamples, sampleRate), Channels: channels,
		Physical: query.Physical, References: query.References,
		BaselineStartMS: query.BaselineStartMS, BaselineEndMS: query.BaselineEndMS,
	}, nil
}

func (s *analysisService) artifacts(ctx context.Context, studyID string, enabled bool) (artifactIndex, error) {
	if !enabled {
		return artifactIndex{}, nil
	}
	events, err := s.events.QueryEvents(ctx, studyID, domain.QueryEventsFilter{Type: domain.EventTypeArtifact})
	if err != nil {
		return artifactIndex{}, err
	}
	return indexArtifacts(events), nil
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

// Each event contributes to exactly one count. RejectedCount tracks artifacts.
type WindowCounts struct {
	CandidateCount int `json:"candidate_count"`
	BoundaryCount  int `json:"boundary_count"`
	GapCount       int `json:"gap_count"`
	InvalidCount   int `json:"invalid_count"`
}

func windowSamples(pre, post int64, rate float64) (int, int) {
	if pre < 0 || post < 0 || pre > math.MaxInt64/1000 || post > math.MaxInt64/1000 {
		return -1, -1
	}
	return int(math.Round(float64(pre) * rate / 1000)), int(math.Round(float64(post) * rate / 1000))
}

// Snap the trigger to the nearest sample, then apply fixed offsets on its clock.
func eventWindow(study *domain.StudyMetadata, onset int64, rate float64, pre, post int) (uint64, uint64, bool) {
	if !study.RecordStartTime.IsZero() {
		onset -= study.RecordStartTime.UnixMicro()
	}
	center := math.Round(float64(onset) * rate / 1e6)
	if onset < 0 || center < float64(pre) || center+float64(post) >= 1<<64 {
		return 0, 0, false
	}
	return uint64(center) - uint64(pre), uint64(center) + uint64(post), true
}
