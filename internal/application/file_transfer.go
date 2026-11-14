package application

import (
	"context"
	"io"
)

type ExportArtifact struct {
	Content          io.ReadSeekCloser
	Filename         string
	SourceFileFormat string
}

// Close releases the generated export and its backing resources.
func (a *ExportArtifact) Close() error {
	if a == nil || a.Content == nil {
		return nil
	}
	return a.Content.Close()
}

func NewExportArtifact(content io.ReadSeekCloser, filename, sourceFileFormat string) *ExportArtifact {
	return &ExportArtifact{
		Content: content, Filename: filename, SourceFileFormat: sourceFileFormat,
	}
}

type fileTransferService struct {
	studies StudyService
	files   FileTransferBackend
}

func NewFileTransferService(studies StudyService, files FileTransferBackend) FileTransferService {
	return &fileTransferService{studies: studies, files: files}
}

func (s *fileTransferService) ExportEDF(ctx context.Context, studyID string) (*ExportArtifact, error) {
	_, err := s.studies.GetStudyMetadata(ctx, studyID)
	if err != nil {
		return nil, err
	}
	return s.files.ExportStudy(ctx, studyID)
}
