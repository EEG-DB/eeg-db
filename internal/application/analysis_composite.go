package application

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb/pkg/domain"
)

type PSDQuery struct {
	StudyID  string
	Study    *domain.StudyMetadata
	Channels []uint16
	Params   PSDParams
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
	Study        *domain.StudyMetadata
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
	channels, err := ComputePSDChannels(ctx, s.signals, request.StudyID, request.Study, request.Channels, request.Params)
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
	base := request.Filter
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
		start, end := qualityBounds(request.Study, base)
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
