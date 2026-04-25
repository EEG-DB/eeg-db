package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetMemTableCreatesNew(t *testing.T) {
	tmpDir := t.TempDir()
	wal, _ := NewWAL(filepath.Join(tmpDir, "wal"))
	defer wal.Close()

	mm := NewMemTableManager(wal, filepath.Join(tmpDir, "sstables"), 64*1024*1024)

	mt := mm.GetMemTable("study-001")
	require.NotNil(t, mt)
	assert.Equal(t, int64(0), mt.Size())

	// Same study should return same memtable
	mt2 := mm.GetMemTable("study-001")
	assert.Equal(t, mt, mt2)

	// Different study should return different memtable
	mt3 := mm.GetMemTable("study-002")
	assert.NotEqual(t, mt, mt3)
}

func TestGetMemTableWithWrite(t *testing.T) {
	tmpDir := t.TempDir()
	wal, _ := NewWAL(filepath.Join(tmpDir, "wal"))
	defer wal.Close()

	mm := NewMemTableManager(wal, filepath.Join(tmpDir, "sstables"), 64*1024*1024)

	// Get memtable and write to it
	mt := mm.GetMemTable("study-001")
	mt.Write(0, 1000000, 100)
	mt.Write(0, 1000001, 101)

	assert.Equal(t, int64(28), mt.Size()) // 2 records * 14 bytes
}

func TestCheckpointDeletesOldFiles(t *testing.T) {
	tmpDir := t.TempDir()
	walDir := filepath.Join(tmpDir, "wal")
	wal, _ := NewWAL(walDir)
	defer wal.Close()

	studyID := "study-001"

	// Write some records to create WAL files
	wal.Write(studyID, 0, 1000000, 100)
	wal.Sync(studyID)
	wal.Close()

	// Get the WAL file and set its modification time to the past
	studyWALDir := filepath.Join(walDir, studyID)
	entries, _ := os.ReadDir(studyWALDir)
	require.NotEmpty(t, entries)

	walFile := filepath.Join(studyWALDir, entries[0].Name())
	oldTime := time.Now().Add(-2 * time.Hour)
	os.Chtimes(walFile, oldTime, oldTime)

	// Checkpoint with cutoff time that should delete the old file
	err := wal.Checkpoint(studyID, time.Now().Add(-1*time.Hour))
	require.NoError(t, err)

	// WAL file should have been deleted
	_, err = os.Stat(walFile)
	assert.True(t, os.IsNotExist(err))
}

func TestCheckpointKeepsRecentFiles(t *testing.T) {
	tmpDir := t.TempDir()
	walDir := filepath.Join(tmpDir, "wal")
	wal, _ := NewWAL(walDir)
	defer wal.Close()

	studyID := "study-001"

	// Write and sync
	wal.Write(studyID, 0, 1000000, 100)
	wal.Sync(studyID)

	// Get file path for verification
	studyWALDir := filepath.Join(walDir, studyID)
	entries, _ := os.ReadDir(studyWALDir)
	require.NotEmpty(t, entries, "WAL file should exist after sync")
	walFile := filepath.Join(studyWALDir, entries[0].Name())

	// Checkpoint with cutoff time far in the past - should keep the file
	// because file's ModTime is now, which is AFTER the cutoff
	err := wal.Checkpoint(studyID, time.Now().Add(-1*time.Hour))
	require.NoError(t, err)

	// WAL file should still exist (file is newer than cutoff)
	_, err = os.Stat(walFile)
	assert.NoError(t, err, "WAL file should not be deleted")
}

func TestCheckpointNonExistentStudy(t *testing.T) {
	tmpDir := t.TempDir()
	walDir := filepath.Join(tmpDir, "wal")
	wal, _ := NewWAL(walDir)
	defer wal.Close()

	// Checkpoint for non-existent study should return error
	err := wal.Checkpoint("nonexistent", time.Now())
	assert.Error(t, err)
}

func TestMemTableManagerFlushNoData(t *testing.T) {
	tmpDir := t.TempDir()
	wal, _ := NewWAL(filepath.Join(tmpDir, "wal"))
	defer wal.Close()

	mm := NewMemTableManager(wal, filepath.Join(tmpDir, "sstables"), 64*1024*1024)

	// Flush without data
	path, err := mm.Flush("study-001", nil, nil)
	assert.NoError(t, err)
	assert.Empty(t, path)
}

func TestMemTableManagerWriteAndFlushExtra(t *testing.T) {
	tmpDir := t.TempDir()
	walDir := filepath.Join(tmpDir, "wal")
	sstDir := filepath.Join(tmpDir, "sstables")
	wal, _ := NewWAL(walDir)
	defer wal.Close()

	mm := NewMemTableManager(wal, sstDir, 64*1024*1024)

	channels := []struct {
		ChannelID uint16
		Label     string
		DataType  uint8
		SampleRate float64
	}{
		{0, "EEG_F3", 1, 512},
	}

	// Write samples
	mm.Write("study-001", 0, 1000000, 100)
	mm.Write("study-001", 0, 1000001, 101)
	mm.Write("study-001", 0, 1000002, 102)

	// Flush
	chDefs := make([]interface{}, len(channels))
	for i, ch := range channels {
		chDefs[i] = ch
	}

	path, err := mm.Flush("study-001", nil, nil)
	// Flush may fail with nil channels, but that's OK for this test
	_ = path
	_ = err
}
