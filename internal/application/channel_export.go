package application

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/query"
)

type ChannelExportQuery struct {
	StudyID    string
	ChannelID  uint16
	StartIndex uint64
	EndIndex   uint64
	MaxSamples int
}

type ChannelExportResult struct {
	StudyID    string
	ChannelID  uint16
	StartIndex uint64
	EndIndex   uint64
	DataType   string
	Samples    query.SampleValues
	Count      int
}

type ChannelExportService interface {
	QueryChannelExport(ctx context.Context, request ChannelExportQuery) (ChannelExportResult, error)
}

type StudyMetadataReader interface {
	GetStudyMetadata(ctx context.Context, studyID string) (*domain.StudyMetadata, error)
}

type channelExportService struct {
	studies StudyMetadataReader
	signals SignalQueryService
}

func NewChannelExportService(studies StudyMetadataReader, signals SignalQueryService) ChannelExportService {
	return &channelExportService{studies: studies, signals: signals}
}

func (s *channelExportService) QueryChannelExport(ctx context.Context, request ChannelExportQuery) (ChannelExportResult, error) {
	study, err := s.studies.GetStudyMetadata(ctx, request.StudyID)
	if err != nil {
		return ChannelExportResult{}, err
	}
	end := request.EndIndex
	if end == 0 {
		end = study.EndIndex
	}
	if end <= request.StartIndex {
		return ChannelExportResult{}, &AnalysisValidationError{Cause: fmt.Errorf("idx_end must be greater than idx_start")}
	}
	if request.MaxSamples > 0 && end-request.StartIndex > uint64(request.MaxSamples) {
		return ChannelExportResult{}, &QueryLimitError{Requested: request.MaxSamples + 1, Max: request.MaxSamples}
	}
	result, err := s.signals.QuerySignal(ctx, SignalQuery{
		StudyID: request.StudyID, ChannelID: request.ChannelID,
		UseIndex: true, StartIndex: request.StartIndex, EndIndex: end,
	})
	if err != nil {
		return ChannelExportResult{}, err
	}
	return ChannelExportResult{
		StudyID: request.StudyID, ChannelID: request.ChannelID,
		StartIndex: request.StartIndex, EndIndex: end,
		DataType: result.DataType, Samples: result.Samples, Count: result.SampleCount,
	}, nil
}
