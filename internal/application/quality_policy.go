package application

import (
	"context"
	"fmt"

	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
)

type qualityService struct {
	studies    StudyMetadataReader
	operations QualityOperations
}

func NewQualityService(studies StudyMetadataReader, operations QualityOperations) QualityService {
	return &qualityService{studies: studies, operations: operations}
}

func (s *qualityService) AddQualityAnnotationByOperator(ctx context.Context, annotation domain.QualityAnnotation, operator string) (domain.QualityAnnotation, error) {
	annotation = domain.NormalizeQualityAnnotation(annotation)
	if annotation.Source == domain.QualitySourceAuto {
		return domain.QualityAnnotation{}, domain.InvalidArgument("use source imported for external quality annotations")
	}
	if annotation.ReviewedBy == "" {
		annotation.ReviewedBy = operator
	}
	if err := s.validateAnnotation(ctx, &annotation); err != nil {
		return domain.QualityAnnotation{}, err
	}
	return s.operations.AddQualityAnnotation(ctx, annotation)
}

func (s *qualityService) UpdateQualityAnnotationByOperator(ctx context.Context, annotation domain.QualityAnnotation, operator string) (domain.QualityAnnotation, error) {
	annotation = domain.NormalizeQualityAnnotation(annotation)
	annotation.ReviewedBy = operator
	if annotation.ID <= 0 {
		return domain.QualityAnnotation{}, domain.InvalidArgument("annotation ID is required")
	}
	if err := s.validateAnnotation(ctx, &annotation); err != nil {
		return domain.QualityAnnotation{}, err
	}
	return s.operations.UpdateQualityAnnotation(ctx, annotation)
}

func (s *qualityService) DeleteQualityAnnotation(ctx context.Context, studyID string, annotationID int64) error {
	if annotationID <= 0 {
		return domain.InvalidArgument("annotation ID is required")
	}
	if _, err := s.studies.GetStudyMetadata(ctx, studyID); err != nil {
		return err
	}
	return s.operations.DeleteQualityAnnotation(ctx, studyID, annotationID)
}

func (s *qualityService) QueryQualityAnnotations(ctx context.Context, filter domain.QueryQualityFilter) ([]domain.QualityAnnotation, error) {
	if err := s.validateFilter(ctx, &filter); err != nil {
		return nil, err
	}
	return s.operations.QueryQualityAnnotations(ctx, filter)
}

func (s *qualityService) QualitySummaries(ctx context.Context, studyID string) ([]domain.QualitySummary, error) {
	if _, err := s.studies.GetStudyMetadata(ctx, studyID); err != nil {
		return nil, err
	}
	return s.operations.QualitySummaries(ctx, studyID)
}

func (s *qualityService) QueryQualityOverview(ctx context.Context, filter domain.QueryQualityFilter) (QualityOverview, error) {
	if err := s.validateFilter(ctx, &filter); err != nil {
		return QualityOverview{}, err
	}
	annotations, summaries, err := s.operations.QueryQualityOverview(ctx, filter)
	if err != nil {
		return QualityOverview{}, err
	}
	return QualityOverview{
		StudyID: filter.StudyID, Count: len(annotations),
		Annotations: annotations, Summaries: summaries,
	}, nil
}

func (s *qualityService) validateAnnotation(ctx context.Context, annotation *domain.QualityAnnotation) error {
	if err := domain.ValidateQualityAnnotation(*annotation); err != nil {
		return domain.InvalidArgument(err.Error())
	}
	study, err := s.studies.GetStudyMetadata(ctx, annotation.StudyID)
	if err != nil {
		return err
	}
	if annotation.ChannelID != nil {
		if _, ok := FindChannel(study, *annotation.ChannelID); !ok {
			return domain.NotFound("channel", fmt.Sprintf("%s/%d", annotation.StudyID, *annotation.ChannelID))
		}
	}
	// Sample positions are canonical. Preserve the explicit indices on
	// detector marks, whose displayed timestamps can be rounded.
	if annotation.EndIndex == 0 {
		clock, err := qualityClock(study, annotation.ChannelID)
		if err != nil {
			return err
		}
		annotation.StartIndex, annotation.EndIndex, err = clock.TimeRange(annotation.StartTimeUS, annotation.EndTimeUS)
		if err != nil {
			return domain.InvalidArgument(err.Error())
		}
		if annotation.StartIndex >= annotation.EndIndex {
			return domain.InvalidArgument("quality time range contains no samples")
		}
	}
	if annotation.EndIndex != 0 {
		var ids []uint16
		if annotation.ChannelID != nil {
			ids = []uint16{*annotation.ChannelID}
		} else {
			for _, ch := range study.Channels {
				ids = append(ids, ch.ChannelID)
			}
		}
		end, err := signalEnd(ctx, s.studies, study, ids)
		if err != nil {
			return err
		}
		if end != 0 && annotation.EndIndex > end {
			return domain.InvalidArgument(fmt.Sprintf("quality end_index %d exceeds signal end_index %d", annotation.EndIndex, end))
		}
	}
	return nil
}

func (s *qualityService) validateFilter(ctx context.Context, filter *domain.QueryQualityFilter) error {
	if err := domain.ValidateQualityFilter(*filter); err != nil {
		return domain.InvalidArgument(err.Error())
	}
	study, err := s.studies.GetStudyMetadata(ctx, filter.StudyID)
	if err != nil {
		return err
	}
	return normalizeQualityRange(study, filter)
}

func qualityClock(study *domain.StudyMetadata, id *uint16) (domain.ChannelDef, error) {
	if id != nil {
		ch, ok := FindChannel(study, *id)
		if !ok {
			return domain.ChannelDef{}, domain.NotFound("channel", fmt.Sprintf("%s/%d", study.StudyID, *id))
		}
		return ch, nil
	}
	if len(study.Channels) == 0 {
		return domain.ChannelDef{}, domain.InvalidArgument("time filtering requires a sample clock")
	}
	first := study.Channels[0]
	for _, ch := range study.Channels[1:] {
		if ch.SampleRate != first.SampleRate {
			return domain.ChannelDef{}, domain.InvalidArgument("specify a channel for quality time ranges on mixed sample rates")
		}
	}
	return first, nil
}

// Use the same relative half-open boundaries for annotations and signal reads.
func normalizeQualityRange(study *domain.StudyMetadata, filter *domain.QueryQualityFilter) error {
	hasTime := filter.StartTimeUS != nil || filter.EndTimeUS != nil
	if !hasTime && filter.ChannelID == nil {
		return nil
	}
	clock, err := qualityClock(study, filter.ChannelID)
	if err != nil || !hasTime {
		return err
	}
	if filter.StartIndex != nil || filter.EndIndex != nil {
		return domain.InvalidArgument("index and time ranges cannot be combined")
	}
	if filter.StartTimeUS != nil {
		n, err := clock.IndexAtOrAfter(*filter.StartTimeUS)
		if err != nil {
			return domain.InvalidArgument(err.Error())
		}
		filter.StartIndex = &n
		filter.StartTimeUS = nil
	}
	if filter.EndTimeUS != nil {
		n, err := clock.IndexAtOrAfter(*filter.EndTimeUS)
		if err != nil {
			return domain.InvalidArgument(err.Error())
		}
		filter.EndIndex = &n
		filter.EndTimeUS = nil
	}
	if err := domain.ValidateQualityFilter(*filter); err != nil {
		return domain.InvalidArgument(err.Error())
	}
	return nil
}
