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
	Path             string
	Filename         string
	SourceFileFormat string
	cleanup          func()
}

func (a *ExportArtifact) Cleanup() {
	if a != nil && a.cleanup != nil {
		a.cleanup()
	}
}

func NewExportArtifact(path, filename, sourceFileFormat string, cleanup func()) *ExportArtifact {
	return &ExportArtifact{
		Path: path, Filename: filename, SourceFileFormat: sourceFileFormat, cleanup: cleanup,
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
) (*domain.Study, error) {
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

	study, err := s.importer.ImportEDFWithSource(ctx, tmpPath, attrs, metadata)
	if err != nil {
		if _, _, incomplete := IncompleteImportDetails(err); incomplete {
			keep = true
		}
		return study, err
	}
	return study, nil
}

func (s *fileTransferService) ImportEDFResume(ctx context.Context, jobID string) (*domain.Study, error) {
	sourcePath, err := s.files.LoadImportSource(jobID)
	if err != nil {
		return nil, err
	}
	study, err := s.importer.ImportEDFResume(ctx, jobID)
	if err != nil {
		return study, err
	}
	_ = s.files.Remove(sourcePath)
	return study, nil
}

func (s *fileTransferService) ExportEDF(ctx context.Context, studyID string) (*ExportArtifact, error) {
	study, err := s.studies.GetStudy(ctx, studyID)
	if err != nil {
		return nil, err
	}
	return s.files.ExportStudy(ctx, study)
}
