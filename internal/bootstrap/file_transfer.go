package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb-storage/pkg/ingest"
	"github.com/eegdb/eegdb-storage/pkg/storage"
)

type localFileTransferBackend struct {
	dataDir  string
	getStudy func(context.Context, string) (*storage.StudyRecord, error)
}

func newLocalFileTransferBackend(dataDir string, getStudy func(context.Context, string) (*storage.StudyRecord, error)) *localFileTransferBackend {
	return &localFileTransferBackend{dataDir: dataDir, getStudy: getStudy}
}

func (b *localFileTransferBackend) SaveUpload(ctx context.Context, source io.Reader, originalName string) (string, error) {
	tmpDir, err := b.ensureTempDir()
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
	defer file.Close()
	if _, err := io.Copy(file, &contextReader{ctx: ctx, reader: source}); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("save upload: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("close upload: %w", err)
	}
	return path, nil
}

func (b *localFileTransferBackend) Remove(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (b *localFileTransferBackend) ExportStudy(ctx context.Context, studyID string) (*application.ExportArtifact, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	study, err := b.getStudy(ctx, studyID)
	if err != nil {
		return nil, err
	}
	source, err := ingest.RequireSourceFileType(study.Study)
	if err != nil {
		return nil, err
	}
	ext := ingest.ExportFileExtension(source)
	tmpDir, err := b.ensureTempDir()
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
	content, err := os.Open(outputPath)
	if err != nil {
		_ = os.Remove(outputPath)
		return nil, fmt.Errorf("open export file: %w", err)
	}
	return application.NewExportArtifact(
		&removingFile{File: content, path: outputPath},
		study.StudyID+ext,
		result.SourceFileFormat,
	), nil
}

func (b *localFileTransferBackend) ensureTempDir() (string, error) {
	tmpDir := filepath.Join(b.dataDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o750); err != nil {
		return "", fmt.Errorf("create transfer temp dir: %w", err)
	}
	return tmpDir, nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

type removingFile struct {
	*os.File
	path string
}

func (f *removingFile) Close() error {
	return errors.Join(f.File.Close(), removeIfExists(f.path))
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (r *contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}
