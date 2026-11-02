package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/query"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type importCommandStub struct {
	originalName string
	content      string
}

func (s *importCommandStub) ImportEDF(
	_ context.Context,
	source io.Reader,
	originalName string,
	_ domain.StudyAttrs,
	_ *domain.SourceFileMetadata,
) (*domain.StudyMetadata, error) {
	content, err := io.ReadAll(source)
	if err != nil {
		return nil, err
	}
	s.originalName = originalName
	s.content = string(content)
	return &domain.StudyMetadata{StudyID: "study-1", NumSamples: 3}, nil
}

func TestRunImportPassesFileContentToApplicationService(t *testing.T) {
	path := filepath.Join(t.TempDir(), "input.edf")
	require.NoError(t, os.WriteFile(path, []byte("edf"), 0o600))
	service := &importCommandStub{}

	study, err := runImport(context.Background(), service, path)

	require.NoError(t, err)
	assert.Equal(t, "study-1", study.StudyID)
	assert.Equal(t, "input.edf", service.originalName)
	assert.Equal(t, "edf", service.content)
}

type queryCommandStub struct {
	request application.SignalQuery
}

func (s *queryCommandStub) GetStudyMetadata(context.Context, string) (*domain.StudyMetadata, error) {
	return &domain.StudyMetadata{
		StudyID:  "study-1",
		Channels: []domain.ChannelDef{{ChannelID: 7, Label: "F3", DataType: domain.DataTypeADC_RAW_INT24}},
	}, nil
}

func (s *queryCommandStub) QuerySignal(_ context.Context, request application.SignalQuery) (application.SignalQueryResult, error) {
	s.request = request
	return application.SignalQueryResult{ChannelResult: query.ChannelResult{
		ChannelID: 7, SampleCount: 3, DataType: "int24", Samples: query.Int24Values([]int32{1, 2, 3}),
	}}, nil
}

func TestRunQueryUsesApplicationSignalQuery(t *testing.T) {
	service := &queryCommandStub{}

	err := runQuery(context.Background(), service, "study-1", "F3")

	require.NoError(t, err)
	assert.Equal(t, "study-1", service.request.StudyID)
	assert.Equal(t, uint16(7), service.request.ChannelID)
}
