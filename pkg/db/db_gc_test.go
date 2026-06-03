package db

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/sstable"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openTestDBWithGC(t *testing.T) *DB {
	t.Helper()
	dir := t.TempDir()
	db, err := Open(Options{
		DataDir:       dir,
		MemTableSize:  64 * 1024 * 1024,
		FlushInterval: 0,
		GCInterval:    0,
		GCGracePeriod: 0,
	})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return db
}

func TestDBDeleteStudyTombstoneAndGC(t *testing.T) {
	db := openTestDBWithGC(t)

	edfPath := createEDFFile(t, 1, 2, 5)
	study, err := db.ImportEDF(edfPath, common.StudyAttrs{Lab: "gc_lab"})
	require.NoError(t, err)
	require.Len(t, study.SSTableFiles, 1)

	sstablePath := study.SSTableFiles[0].FilePath
	_, err = os.Stat(sstablePath)
	require.NoError(t, err)

	require.NoError(t, db.DeleteStudy(study.StudyID))

	_, err = db.GetStudy(study.StudyID)
	assert.Error(t, err)

	ok, err := sstable.IsTombstone(sstablePath)
	require.NoError(t, err)
	assert.True(t, ok)

	_, err = os.Stat(sstablePath)
	require.NoError(t, err, "file should remain until GC")

	_, err = sstable.NewReader(sstablePath)
	assert.Error(t, err)

	n, err := db.store.PendingGCCount()
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	require.NoError(t, db.RunStorageGC())

	_, err = os.Stat(sstablePath)
	assert.True(t, os.IsNotExist(err))

	n, err = db.store.PendingGCCount()
	require.NoError(t, err)
	assert.Equal(t, 0, n)
}

func TestDBDeleteStudyRemovesWAL(t *testing.T) {
	db := openTestDBWithGC(t)

	study := mustCreateStudy(t, db, &common.Study{
		Channels: []common.ChannelDef{
			{ChannelID: 0, Label: "EEG", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 256},
		},
	})

	require.NoError(t, db.WriteSample(study.StudyID, 0, 1, 100))

	walDir := filepath.Join(db.dataDir, "wal", study.StudyID)
	_, err := os.Stat(walDir)
	require.NoError(t, err)

	require.NoError(t, db.DeleteStudy(study.StudyID))

	_, err = os.Stat(walDir)
	assert.True(t, os.IsNotExist(err))
}
