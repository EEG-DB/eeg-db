package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/eegdb/eegdb/pkg/domain"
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

type incompleteImport interface {
	error
	PartialStudy() *domain.Study
	ResumeJobID() string
}

// IncompleteImportDetails extracts transport-safe resume details.
func IncompleteImportDetails(err error) (*domain.Study, string, bool) {
	var incomplete incompleteImport
	if !errors.As(err, &incomplete) {
		return nil, "", false
	}
	return incomplete.PartialStudy(), incomplete.ResumeJobID(), true
}

type fileTransferService struct {
	studies  StudyService
	importer ImportBackend
	files    FileTransferBackend
}

func NewFileTransferService(studies StudyService, importer ImportBackend, files FileTransferBackend) FileTransferService {
	return &fileTransferService{studies: studies, importer: importer, files: files}
}

func (s *fileTransferService) ImportEDF(
	ctx context.Context,
	source io.Reader,
	originalName string,
	attrs domain.StudyAttrs,
	metadata *domain.SourceFileMetadata,
) (*domain.StudyMetadata, error) {
	if source == nil {
		return nil, fmt.Errorf("uploaded file is required")
	}
	tmpPath, err := s.files.SaveUpload(ctx, source, originalName)
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = s.files.Remove(tmpPath)
		}
	}()
	if metadata == nil {
		metadata = &domain.SourceFileMetadata{}
	} else {
		copy := *metadata
		metadata = &copy
	}
	metadata.OriginalName = filepath.Base(originalName)
	metadata.StoredPath = ""

	study, err := s.importer.ImportUploadedEDF(ctx, tmpPath, attrs, metadata)
	if err != nil {
		if _, _, incomplete := IncompleteImportDetails(err); incomplete {
			keep = true
		}
		return study.Metadata(), err
	}
	return study.Metadata(), nil
}

func (s *fileTransferService) ImportEDFResume(ctx context.Context, jobID string) (*domain.StudyMetadata, error) {
	study, err := s.importer.ImportEDFResume(ctx, jobID)
	return study.Metadata(), err
}

func (s *fileTransferService) ExportEDF(ctx context.Context, studyID string) (*ExportArtifact, error) {
	_, err := s.studies.GetStudyMetadata(ctx, studyID)
	if err != nil {
		return nil, err
	}
	return s.files.ExportStudy(ctx, studyID)
}
