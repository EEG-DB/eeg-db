package application

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type transferStudyService struct{}

func (transferStudyService) CreateStudyMetadata(context.Context, *domain.StudyMetadata) (*domain.StudyMetadata, error) {
	return nil, nil
}
func (transferStudyService) GetStudyMetadata(context.Context, string) (*domain.StudyMetadata, error) {
	return nil, errors.New("not implemented")
}
func (transferStudyService) ListStudies(context.Context) ([]string, error) { return nil, nil }
func (transferStudyService) FindStudyMetadata(context.Context, map[string]string) ([]*domain.StudyMetadata, error) {
	return nil, nil
}
func (transferStudyService) UpdateStudyMetadata(context.Context, string, domain.StudyMetadataUpdate) (*domain.StudyMetadata, error) {
	return nil, nil
}
func (transferStudyService) DeleteStudyWithAuditDetail(context.Context, string, map[string]interface{}) error {
	return nil
}

type transferImportBackend struct {
	paths      []string
	incomplete bool
}

type transferFileBackend struct {
	dir string
}

func (f transferFileBackend) SaveUpload(_ context.Context, source io.Reader, originalName string) (string, error) {
	file, err := os.CreateTemp(f.dir, "upload-*"+filepath.Ext(originalName))
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(file, source); err != nil {
		file.Close()
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	return file.Name(), nil
}

func (f transferFileBackend) Remove(path string) error { return os.Remove(path) }
func (f transferFileBackend) ExportStudy(context.Context, string) (*ExportArtifact, error) {
	return nil, errors.New("not implemented")
}

func (f *transferImportBackend) ImportUploadedEDF(
	_ context.Context,
	path string,
	_ domain.StudyAttrs,
	source *domain.SourceFileMetadata,
) (*domain.Study, error) {
	f.paths = append(f.paths, path)
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	if source.StoredPath != "" {
		return nil, errors.New("temporary upload path leaked into source metadata")
	}
	study := &domain.Study{StudyID: "study"}
	if f.incomplete {
		return study, &ingest.IncompleteError{Study: study, JobID: "resume", Cause: errors.New("paused")}
	}
	return study, nil
}

func (f *transferImportBackend) ImportEDFResume(context.Context, string) (*domain.Study, error) {
	return nil, errors.New("not implemented")
}

func TestFileTransferUsesUniqueUploadsAndCleansCompletedImports(t *testing.T) {
	backend := &transferImportBackend{}
	service := NewFileTransferService(transferStudyService{}, backend, transferFileBackend{dir: t.TempDir()})

	for range 2 {
		_, err := service.ImportEDF(
			context.Background(),
			bytes.NewBufferString("edf"),
			"same-name.edf",
			domain.StudyAttrs{},
			&domain.SourceFileMetadata{},
		)
		require.NoError(t, err)
	}
	require.Len(t, backend.paths, 2)
	assert.NotEqual(t, backend.paths[0], backend.paths[1])
	for _, path := range backend.paths {
		_, err := os.Stat(path)
		assert.True(t, os.IsNotExist(err), path)
	}
}

func TestFileTransferRetainsOnlyResumableUpload(t *testing.T) {
	backend := &transferImportBackend{incomplete: true}
	service := NewFileTransferService(transferStudyService{}, backend, transferFileBackend{dir: t.TempDir()})

	_, err := service.ImportEDF(
		context.Background(),
		bytes.NewBufferString("edf"),
		"recording.edf",
		domain.StudyAttrs{},
		&domain.SourceFileMetadata{},
	)
	var incomplete *ingest.IncompleteError
	require.ErrorAs(t, err, &incomplete)
	require.Len(t, backend.paths, 1)
	_, statErr := os.Stat(backend.paths[0])
	require.NoError(t, statErr)
	require.NoError(t, os.Remove(backend.paths[0]))
}
