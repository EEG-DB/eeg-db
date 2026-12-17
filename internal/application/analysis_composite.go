package application

import (
	"context"
	"fmt"

	domain "github.com/EEG-DB/eegdb-storage"
)

type PSDQuery struct {
	StudyID    string
	Channels   []uint16
	Params     PSDParams
	MaxSamples int
}

type PSDResult struct {
	StudyID    string       `json:"study_id"`
	StartIndex uint64       `json:"idx_start"`
	EndIndex   uint64       `json:"idx_end"`
	Physical   bool         `json:"physical"`
	References []uint16     `json:"references,omitempty"`
	Channels   []PSDChannel `json:"channels"`
}

type QualityScoresQuery struct {
	StudyID      string
	Filter       domain.QueryQualityFilter
	Channels     []uint16
	RangeSamples uint64
	RangeStep    uint64
	MaxRanges    int
}

type QualityScoresResult struct {
	StudyID      string                `json:"study_id"`
	Study        domain.QualityScore   `json:"study"`
	Channels     []domain.QualityScore `json:"channels"`
	Ranges       []domain.QualityScore `json:"ranges,omitempty"`
	RangeSamples uint64                `json:"range_samples,omitempty"`
	RangeStep    uint64                `json:"range_step,omitempty"`
}

func (s *analysisService) QueryPSD(ctx context.Context, request PSDQuery) (PSDResult, error) {
	study, err := s.studies.GetStudyMetadata(ctx, request.StudyID)
	if err != nil {
		return PSDResult{}, err
	}
	request.Channels, err = resolveAnalysisChannels(study, request.Channels, false)
	if err != nil {
		return PSDResult{}, err
	}
	if err := validateReferences(study, request.Params.References); err != nil {
		return PSDResult{}, err
	}
	if request.Params.EndIndex == 0 || request.Params.EndIndex == ^uint64(0) {
		request.Params.EndIndex, err = signalEnd(ctx, s.studies, study, request.Channels)
		if err != nil {
			return PSDResult{}, err
		}
	}
	if request.Params.EndIndex <= request.Params.StartIndex {
		return PSDResult{}, &AnalysisValidationError{Cause: fmt.Errorf("idx_end must be > idx_start")}
	}
	if err := enforceSampleLimit(request.Params.EndIndex-request.Params.StartIndex, len(request.Channels), request.MaxSamples); err != nil {
		return PSDResult{}, err
	}
	channels, err := ComputePSDChannels(ctx, s.signals, request.StudyID, study, request.Channels, request.Params)
	if err != nil {
		return PSDResult{}, err
	}
	return PSDResult{
		StudyID: request.StudyID, StartIndex: request.Params.StartIndex, EndIndex: request.Params.EndIndex,
		Physical: request.Params.Physical, References: request.Params.References, Channels: channels,
	}, nil
}

func (s *analysisService) QueryQualityScores(ctx context.Context, request QualityScoresQuery) (QualityScoresResult, error) {
	if s.quality == nil {
		return QualityScoresResult{}, fmt.Errorf("quality service is not configured")
	}
	study, err := s.studies.GetStudyMetadata(ctx, request.StudyID)
	if err != nil {
		return QualityScoresResult{}, err
	}
	request.Channels, err = resolveAnalysisChannels(study, request.Channels, true)
	if err != nil {
		return QualityScoresResult{}, err
	}
	base := request.Filter
	if err := normalizeQualityRange(study, &base); err != nil {
		return QualityScoresResult{}, err
	}
	base.ChannelID = nil
	studyScore, err := s.quality.QualityScore(ctx, base)
	if err != nil {
		return QualityScoresResult{}, err
	}
	channelScores := make([]domain.QualityScore, 0, len(request.Channels))
	for _, channelID := range request.Channels {
		filter := base
		channel := channelID
		filter.ChannelID = &channel
		score, err := s.quality.QualityScore(ctx, filter)
		if err != nil {
			return QualityScoresResult{}, err
		}
		channelScores = append(channelScores, score)
	}
	var ranges []domain.QualityScore
	if request.RangeSamples > 0 {
		start, end := qualityBounds(study, base)
		if base.EndIndex == nil {
			if _, ok := s.studies.(CoverageReader); ok {
				end, err = signalEnd(ctx, s.studies, study, request.Channels)
				if err != nil {
					return QualityScoresResult{}, err
				}
			}
		}
		if end <= start {
			return QualityScoresResult{}, fmt.Errorf("quality score range is empty")
		}
		ranges, err = ComputeQualityRangeScores(
			ctx, s.quality, base, request.Channels, start, end,
			request.RangeSamples, request.RangeStep, request.MaxRanges,
		)
		if err != nil {
			return QualityScoresResult{}, err
		}
	}
	return QualityScoresResult{
		StudyID: request.StudyID, Study: studyScore, Channels: channelScores, Ranges: ranges,
		RangeSamples: request.RangeSamples, RangeStep: request.RangeStep,
	}, nil
}

func resolveAnalysisChannels(study *domain.StudyMetadata, requested []uint16, defaultAll bool) ([]uint16, error) {
	if len(requested) == 0 {
		if len(study.Channels) == 0 {
			return nil, domain.InvalidArgument("channels is required")
		}
		if !defaultAll {
			return []uint16{study.Channels[0].ChannelID}, nil
		}
		requested = make([]uint16, 0, len(study.Channels))
		for _, channel := range study.Channels {
			requested = append(requested, channel.ChannelID)
		}
	}
	for _, channelID := range requested {
		if _, ok := FindChannel(study, channelID); !ok {
			return nil, domain.NotFound("channel", fmt.Sprintf("%s/%d", study.StudyID, channelID))
		}
	}
	return requested, nil
}

func qualityBounds(study *domain.StudyMetadata, filter domain.QueryQualityFilter) (uint64, uint64) {
	start, end := study.StartIndex, study.EndIndex
	if filter.StartIndex != nil {
		start = *filter.StartIndex
	}
	if filter.EndIndex != nil {
		end = *filter.EndIndex
	}
	if end == 0 && study.NumSamples > 0 {
		end = start + uint64(study.NumSamples)
	}
	return start, end
}

func validateReferences(study *domain.StudyMetadata, references []uint16) error {
	for _, id := range references {
		ch, ok := FindChannel(study, id)
		if !ok {
			return domain.NotFound("reference channel", fmt.Sprintf("%s/%d", study.StudyID, id))
		}
		if ch.DataType != domain.DataTypeADC_RAW_INT16 {
			return domain.InvalidArgument(fmt.Sprintf("rereference requires int16 reference channel %d", id))
		}
	}
	return nil
}
