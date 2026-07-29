package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestColdStorageDownloadOnRead(t *testing.T) {
	dir := t.TempDir()
	coldDir := filepath.Join(dir, "cold")
	opts := DefaultOptions()
	opts.DataDir = dir
	opts.FlushInterval = 0
	opts.GCInterval = 0
	opts.ColdStorage = ColdStorageOptions{
		Enabled:      true,
		Provider:     "local",
		LocalDir:     coldDir,
		OffloadLevel: 2,
	}

	db, err := Open(opts)
	require.NoError(t, err)
	defer db.Close()

	study := &storage.StudyRecord{
		Study: &domain.Study{StudyID: "cold-read"},
		SSTableFiles: []domain.SSTableRef{{
			FilePath:   filepath.Join(dir, "sstables", "missing.edb"),
			RemoteKey:  "cold-read/L2_test.edb",
			Level:      2,
			IndexRange: domain.IndexRange{Start: 0, End: 1},
		}},
	}
	require.NoError(t, db.store.CreateRecord(context.Background(), study))

	payload := []byte("fake-sstable")
	require.NoError(t, db.coldStore.Upload(context.Background(),
		writeTempFile(t, payload),
		study.SSTableFiles[0].RemoteKey,
	))
	_, err = os.Stat(study.SSTableFiles[0].FilePath)
	assert.True(t, os.IsNotExist(err))

	path, err := db.ensureSSTableLocal(study.SSTableFiles[0])
	require.NoError(t, err)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, payload, data)
}

func writeTempFile(t *testing.T, data []byte) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "src.edb")
	require.NoError(t, os.WriteFile(f, data, 0644))
	return f
}
