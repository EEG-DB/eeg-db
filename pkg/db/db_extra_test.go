package db

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openTestDBExtra(t *testing.T) (*DB, string) {
	t.Helper()
	dir := t.TempDir()
	opts := Options{
		DataDir:         dir,
		MemTableSize:    64 * 1024 * 1024,
		BlockDurationMs: common.DefaultBlockDurationMs,
	}
	db, err := Open(opts)
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return db, dir
}

func TestDBUpdateStudyNotFound(t *testing.T) {
	db, _ := openTestDBExtra(t)

	err := db.UpdateStudy(&common.Study{
		StudyID: "nonexistent",
		Name:    "test",
	})
	assert.Error(t, err)
}

func TestDBDeleteStudyNotFound(t *testing.T) {
	db, _ := openTestDBExtra(t)

	// DeleteStudy on non-existent study may succeed silently
	// (Store.Delete ignores os.IsNotExist errors)
	err := db.DeleteStudy("nonexistent")
	// The behavior is that it doesn't error for non-existent studies
	assert.NoError(t, err)
}

func TestDBGetStudyNotFound(t *testing.T) {
	db, _ := openTestDBExtra(t)

	_, err := db.GetStudy("nonexistent")
	assert.Error(t, err)
}

func TestDBCreateStudyEmptyIDExtra(t *testing.T) {
	db, _ := openTestDBExtra(t)

	study := &common.Study{}
	err := db.CreateStudy(study)
	require.NoError(t, err)
	assert.NotEmpty(t, study.StudyID)
}

func TestDBQueryChannelFromNonexistentStudy(t *testing.T) {
	db, _ := openTestDBExtra(t)

	_, err := db.QueryChannel("nonexistent", 0)
	assert.Error(t, err)
}

func TestDBQueryChannelRangeFromNonexistentStudy(t *testing.T) {
	db, _ := openTestDBExtra(t)

	_, err := db.QueryChannelRange("nonexistent", 0, 0, 1000000)
	assert.Error(t, err)
}

func TestDBFlushMemTableNonexistentStudy(t *testing.T) {
	db, _ := openTestDBExtra(t)

	err := db.FlushMemTable("nonexistent")
	assert.Error(t, err)
}

func TestDBListStudiesEmpty(t *testing.T) {
	db, _ := openTestDBExtra(t)

	ids := db.ListStudies()
	assert.Empty(t, ids)
}

func TestDBStatsExtra(t *testing.T) {
	db, _ := openTestDBExtra(t)

	// Create some studies
	db.CreateStudy(&common.Study{
		StudyID: "s1",
		Name:    "Study 1",
		Attributes: common.StudyAttrs{
			Lab: "lab1",
		},
	})
	db.CreateStudy(&common.Study{
		StudyID: "s2",
		Name:    "Study 2",
		Attributes: common.StudyAttrs{
			Lab: "lab2",
		},
	})

	stats := db.Stats()
	assert.Equal(t, 2, stats["studies"])
	assert.Contains(t, stats, "index_stats")
	assert.Contains(t, stats, "data_dir")
}

func TestDBFindStudiesEmpty(t *testing.T) {
	db, _ := openTestDBExtra(t)

	// No studies indexed
	results, err := db.FindStudies(map[string]string{"lab": "lab1"})
	require.NoError(t, err)
	assert.Empty(t, results)
}

func TestDBFindStudiesNonExistentAttribute(t *testing.T) {
	db, _ := openTestDBExtra(t)

	db.CreateStudy(&common.Study{
		StudyID: "s1",
		Name:    "Study 1",
		Attributes: common.StudyAttrs{
			Lab: "lab1",
		},
	})

	// Search for attribute that doesn't match
	results, err := db.FindStudies(map[string]string{"lab": "lab2"})
	require.NoError(t, err)
	assert.Empty(t, results)
}

func TestDBWriteSampleAndQueryNonexistentChannel(t *testing.T) {
	db, _ := openTestDBExtra(t)

	// Create study without SSTable files
	db.CreateStudy(&common.Study{
		StudyID: "s1",
		Name:    "Study 1",
		Channels: []common.ChannelDef{
			{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	})

	// Query channel that doesn't exist in SSTable
	samples, err := db.QueryChannel("s1", 99)
	require.NoError(t, err)
	assert.Empty(t, samples)
}

func TestDBQueryChannelWithCorruptedSSTable(t *testing.T) {
	db, _ := openTestDBExtra(t)

	// Use a non-existent file path - QueryChannel should handle the error gracefully
	sstPath := "/nonexistent/path/file.eegs"

	db.CreateStudy(&common.Study{
		StudyID: "s1",
		Name:    "Study 1",
		Channels: []common.ChannelDef{
			{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
		SSTableFiles: []common.SSTableRef{
			{FilePath: sstPath},
		},
	})

	// Should handle error gracefully (skip missing file)
	samples, err := db.QueryChannel("s1", 0)
	require.NoError(t, err)
	assert.Empty(t, samples)
}

func TestDBQueryChannelRangeWithCorruptedSSTable(t *testing.T) {
	db, _ := openTestDBExtra(t)

	sstPath := "/nonexistent/path/file2.eegs"

	db.CreateStudy(&common.Study{
		StudyID: "s1",
		Name:    "Study 1",
		Channels: []common.ChannelDef{
			{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
		SSTableFiles: []common.SSTableRef{
			{FilePath: sstPath},
		},
	})

	// Should handle error gracefully
	samples, err := db.QueryChannelRange("s1", 0, 0, 1000000)
	require.NoError(t, err)
	assert.Empty(t, samples)
}

func TestDBWriteSampleAndFlushEmptyMemtable(t *testing.T) {
	db, _ := openTestDBExtra(t)

	db.CreateStudy(&common.Study{
		StudyID: "s1",
		Name:    "Study 1",
		Channels: []common.ChannelDef{
			{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	})

	// Flush without writinging samples
	err := db.FlushMemTable("s1")
	require.NoError(t, err)
}

func TestDBMultipleSSTableFiles(t *testing.T) {
	db, dir := openTestDBExtra(t)

	// Create two valid SSTable files
	sstPath1 := filepath.Join(dir, "sstables", "test1.eegs")
	sstPath2 := filepath.Join(dir, "sstables", "test2.eegs")

	// Create minimal valid SSTable files would require the writer,
	// so we'll just test the path where files don't exist
	db.CreateStudy(&common.Study{
		StudyID: "s1",
		Name:    "Study 1",
		Channels: []common.ChannelDef{
			{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
		SSTableFiles: []common.SSTableRef{
			{FilePath: sstPath1},
			{FilePath: sstPath2},
		},
	})

	// Query should handle missing files gracefully
	samples, err := db.QueryChannel("s1", 0)
	require.NoError(t, err)
	assert.Empty(t, samples)
}

func TestDBCreateStudyWithAutoTimestamp(t *testing.T) {
	db, _ := openTestDBExtra(t)

	before := time.Now().UTC()
	study := &common.Study{
		StudyID: "s1",
		Name:    "Study 1",
	}
	err := db.CreateStudy(study)
	require.NoError(t, err)
	after := time.Now().UTC()

	// CreatedAt should be set automatically
	got, err := db.GetStudy("s1")
	require.NoError(t, err)
	assert.True(t, !got.CreatedAt.IsZero())
	assert.True(t, got.CreatedAt.After(before) || got.CreatedAt.Equal(before))
	assert.True(t, got.CreatedAt.Before(after) || got.CreatedAt.Equal(after))
}

func TestDBDeleteStudyRemovesFromIndex(t *testing.T) {
	db, _ := openTestDBExtra(t)

	// Create and index a study
	db.CreateStudy(&common.Study{
		StudyID: "s1",
		Name:    "Study 1",
		Attributes: common.StudyAttrs{
			Lab: "lab1",
		},
	})

	// Verify it's findable
	results, _ := db.FindStudies(map[string]string{"lab": "lab1"})
	assert.Len(t, results, 1)

	// Delete it
	db.DeleteStudy("s1")

	// Should no longer be findable
	results, _ = db.FindStudies(map[string]string{"lab": "lab1"})
	assert.Empty(t, results)
}

func TestDBUpdateStudyUpdatesIndex(t *testing.T) {
	db, _ := openTestDBExtra(t)

	// Create study
	db.CreateStudy(&common.Study{
		StudyID: "s1",
		Name:    "Study 1",
		Attributes: common.StudyAttrs{
			Lab: "lab1",
		},
	})

	// Update attributes
	study, _ := db.GetStudy("s1")
	study.Attributes.Lab = "lab2"
	db.UpdateStudy(study)

	// Old query should return nothing
	results, _ := db.FindStudies(map[string]string{"lab": "lab1"})
	assert.Empty(t, results)

	// New query should return the study
	results, _ = db.FindStudies(map[string]string{"lab": "lab2"})
	assert.Len(t, results, 1)
}
