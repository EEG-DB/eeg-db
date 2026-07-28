package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/ingest"
)

type ExportArtifact struct {
	Path             string
	Filename         string
	SourceFileFormat string
}

func (a *ExportArtifact) Cleanup() {
	if a != nil && a.Path != "" {
		_ = os.Remove(a.Path)
	}
}

type fileTransferService struct {
	studies  StudyService
	importer ImportBackend
	dataDir  string
}

func NewFileTransferService(studies StudyService, importer ImportBackend, dataDir string) FileTransferService {
	return &fileTransferService{studies: studies, importer: importer, dataDir: dataDir}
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
	tmpPath, err := s.copyUpload(ctx, source, originalName)
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tmpPath)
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
		var incomplete *ingest.IncompleteError
		if errors.As(err, &incomplete) {
			keep = true
		}
		return study, err
	}
	return study, nil
}

func (s *fileTransferService) ImportEDFResume(ctx context.Context, jobID string) (*domain.Study, error) {
	job, err := ingest.LoadImportJob(s.dataDir, jobID)
	if err != nil {
		return nil, err
	}
	study, err := s.importer.ImportEDFResume(ctx, jobID)
	if err != nil {
		return study, err
	}
	_ = os.Remove(job.FilePath)
	return study, nil
}

func (s *fileTransferService) ExportEDF(ctx context.Context, studyID string) (*ExportArtifact, error) {
	study, err := s.studies.GetStudy(ctx, studyID)
	if err != nil {
		return nil, err
	}
	source, err := ingest.RequireSourceFileType(study)
	if err != nil {
		return nil, err
	}
	ext := ingest.ExportFileExtension(source)
	tmpDir, err := s.ensureTempDir()
	if err != nil {
		return nil, err
	}
	file, err := os.CreateTemp(tmpDir, "export-*"+ext)
	if err != nil {
		return nil, fmt.Errorf("create export file: %w", err)
	}
	outputPath := file.Name()
	if err := file.Close(); err != nil {
		_ = os.Remove(outputPath)
		return nil, fmt.Errorf("close export file: %w", err)
	}
	result, err := ingest.NewEDFExporter().Export(study, outputPath)
	if err != nil {
		_ = os.Remove(outputPath)
		return nil, err
	}
	return &ExportArtifact{
		Path:             outputPath,
		Filename:         studyID + ext,
		SourceFileFormat: result.SourceFileFormat,
	}, nil
}

func (s *fileTransferService) copyUpload(ctx context.Context, source io.Reader, originalName string) (string, error) {
	tmpDir, err := s.ensureTempDir()
	if err != nil {
		return "", err
	}
	ext := filepath.Ext(filepath.Base(originalName))
	if len(ext) > 16 || strings.ContainsAny(ext, `/\`) {
		ext = ""
	}
	file, err := os.CreateTemp(tmpDir, "upload-*"+ext)
	if err != nil {
		return "", fmt.Errorf("create upload file: %w", err)
	}
	path := file.Name()
	defer func() {
		if file != nil {
			_ = file.Close()
		}
	}()
	if _, err := io.Copy(file, &contextReader{ctx: ctx, reader: source}); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("save upload: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("close upload: %w", err)
	}
	file = nil
	return path, nil
}

func (s *fileTransferService) ensureTempDir() (string, error) {
	tmpDir := filepath.Join(s.dataDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o750); err != nil {
		return "", fmt.Errorf("create transfer temp dir: %w", err)
	}
	return tmpDir, nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}
