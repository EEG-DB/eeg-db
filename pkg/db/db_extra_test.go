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

	mustCreateStudy(t, db, &common.Study{
		Name: "Study 1",
		Attributes: common.StudyAttrs{
			Lab: "lab1",
		},
	})
	mustCreateStudy(t, db, &common.Study{
		Name: "Study 2",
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

	mustCreateStudy(t, db, &common.Study{
		Name: "Study 1",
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

	s := mustCreateStudy(t, db, &common.Study{
		Name: "Study 1",
		Channels: []common.ChannelDef{
			{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	})

	// Query channel that doesn't exist in SSTable
	samples, err := db.QueryChannel(s.StudyID, 99)
	require.NoError(t, err)
	assert.Empty(t, samples)
}

func TestDBQueryChannelWithCorruptedSSTable(t *testing.T) {
	db, _ := openTestDBExtra(t)

	sstPath := "/nonexistent/path/file.eegs"

	s := mustCreateStudy(t, db, &common.Study{
		Name: "Study 1",
		Channels: []common.ChannelDef{
			{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
		SSTableFiles: []common.SSTableRef{
			{FilePath: sstPath},
		},
	})

	samples, err := db.QueryChannel(s.StudyID, 0)
	require.NoError(t, err)
	assert.Empty(t, samples)
}

func TestDBQueryChannelRangeWithCorruptedSSTable(t *testing.T) {
	db, _ := openTestDBExtra(t)

	sstPath := "/nonexistent/path/file2.eegs"

	s := mustCreateStudy(t, db, &common.Study{
		Name: "Study 1",
		Channels: []common.ChannelDef{
			{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
		SSTableFiles: []common.SSTableRef{
			{FilePath: sstPath},
		},
	})

	samples, err := db.QueryChannelRange(s.StudyID, 0, 0, 1000000)
	require.NoError(t, err)
	assert.Empty(t, samples)
}

func TestDBWriteSampleAndFlushEmptyMemtable(t *testing.T) {
	db, _ := openTestDBExtra(t)

	s := mustCreateStudy(t, db, &common.Study{
		Name: "Study 1",
		Channels: []common.ChannelDef{
			{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	})

	err := db.FlushMemTable(s.StudyID)
	require.NoError(t, err)
}

func TestDBMultipleSSTableFiles(t *testing.T) {
	db, dir := openTestDBExtra(t)

	sstPath1 := filepath.Join(dir, "sstables", "test1.eegs")
	sstPath2 := filepath.Join(dir, "sstables", "test2.eegs")

	s := mustCreateStudy(t, db, &common.Study{
		Name: "Study 1",
		Channels: []common.ChannelDef{
			{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
		SSTableFiles: []common.SSTableRef{
			{FilePath: sstPath1},
			{FilePath: sstPath2},
		},
	})

	samples, err := db.QueryChannel(s.StudyID, 0)
	require.NoError(t, err)
	assert.Empty(t, samples)
}

func TestDBCreateStudyWithAutoTimestamp(t *testing.T) {
	db, _ := openTestDBExtra(t)

	before := time.Now().UTC()
	study := mustCreateStudy(t, db, &common.Study{Name: "Study 1"})
	after := time.Now().UTC()

	got, err := db.GetStudy(study.StudyID)
	require.NoError(t, err)
	assert.True(t, !got.CreatedAt.IsZero())
	assert.True(t, got.CreatedAt.After(before) || got.CreatedAt.Equal(before))
	assert.True(t, got.CreatedAt.Before(after) || got.CreatedAt.Equal(after))
}

func TestDBDeleteStudyRemovesFromIndex(t *testing.T) {
	db, _ := openTestDBExtra(t)

	s := mustCreateStudy(t, db, &common.Study{
		Name: "Study 1",
		Attributes: common.StudyAttrs{
			Lab: "lab1",
		},
	})

	results, _ := db.FindStudies(map[string]string{"lab": "lab1"})
	assert.Len(t, results, 1)

	db.DeleteStudy(s.StudyID)

	results, _ = db.FindStudies(map[string]string{"lab": "lab1"})
	assert.Empty(t, results)
}

func TestDBUpdateStudyUpdatesIndex(t *testing.T) {
	db, _ := openTestDBExtra(t)

	s := mustCreateStudy(t, db, &common.Study{
		Name: "Study 1",
		Attributes: common.StudyAttrs{
			Lab: "lab1",
		},
	})

	study, _ := db.GetStudy(s.StudyID)
	study.Attributes.Lab = "lab2"
	db.UpdateStudy(study)

	results, _ := db.FindStudies(map[string]string{"lab": "lab1"})
	assert.Empty(t, results)

	results, _ = db.FindStudies(map[string]string{"lab": "lab2"})
	assert.Len(t, results, 1)
}
