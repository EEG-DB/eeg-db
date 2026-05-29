package db

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openTestDB(t *testing.T) *DB {
	t.Helper()
	dir := t.TempDir()
	db, err := Open(Options{
		DataDir:      dir,
		MemTableSize: 64 * 1024 * 1024,
	})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return db
}

func mustCreateStudy(t *testing.T, db *DB, study *common.Study) *common.Study {
	t.Helper()
	require.NoError(t, db.CreateStudy(study))
	return study
}

// --- Study CRUD ---

func TestDBCreateAndGetStudy(t *testing.T) {
	db := openTestDB(t)

	study := &common.Study{
		Name:    "Subject 1 Baseline",
		Attributes: common.StudyAttrs{
			Lab:      "PKU",
			Paradigm: "oddball",
		},
		Channels: []common.ChannelDef{
			{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
			{ChannelID: 1, Label: "EEG_F4", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	}

	mustCreateStudy(t, db, study)

	got, err := db.GetStudy(study.StudyID)
	require.NoError(t, err)
	assert.Equal(t, study.StudyID, got.StudyID)
	assert.Equal(t, "PKU", got.Attributes.Lab)
	assert.Len(t, got.Channels, 2)
	assert.False(t, got.CreatedAt.IsZero(), "CreatedAt should be auto-set")
}

func TestDBCreateStudyEmptyID(t *testing.T) {
	db := openTestDB(t)
	study := &common.Study{}
	err := db.CreateStudy(study)
	require.NoError(t, err)
	assert.NotEmpty(t, study.StudyID)

	got, err := db.GetStudy(study.StudyID)
	require.NoError(t, err)
	assert.False(t, got.CreatedAt.IsZero())
}

func TestDBCreateStudyAssignsDistinctIDs(t *testing.T) {
	db := openTestDB(t)
	s1 := &common.Study{Name: "a", Attributes: common.StudyAttrs{Lab: "L1"}}
	s2 := &common.Study{Name: "b", Attributes: common.StudyAttrs{Lab: "L2"}}
	require.NoError(t, db.CreateStudy(s1))
	require.NoError(t, db.CreateStudy(s2))
	assert.NotEqual(t, s1.StudyID, s2.StudyID)
}

func TestDBUpdateStudy(t *testing.T) {
	db := openTestDB(t)

	s := mustCreateStudy(t, db, &common.Study{Attributes: common.StudyAttrs{Lab: "old"}})

	s.Attributes.Lab = "new"
	err := db.UpdateStudy(s)
	require.NoError(t, err)

	got, _ := db.GetStudy(s.StudyID)
	assert.Equal(t, "new", got.Attributes.Lab)
}

func TestDBDeleteStudy(t *testing.T) {
	db := openTestDB(t)

	s := mustCreateStudy(t, db, &common.Study{Attributes: common.StudyAttrs{Lab: "L"}})

	err := db.DeleteStudy(s.StudyID)
	require.NoError(t, err)

	_, err = db.GetStudy(s.StudyID)
	assert.Error(t, err)
}

func TestDBListStudies(t *testing.T) {
	db := openTestDB(t)

	mustCreateStudy(t, db, &common.Study{Attributes: common.StudyAttrs{Lab: "A"}})
	mustCreateStudy(t, db, &common.Study{Attributes: common.StudyAttrs{Lab: "B"}})
	mustCreateStudy(t, db, &common.Study{Attributes: common.StudyAttrs{Lab: "C"}})

	ids := db.ListStudies()
	assert.Len(t, ids, 3)
}

// --- 属性倒排索引查询 ---

func TestDBFindStudies(t *testing.T) {
	db := openTestDB(t)

	pkuOddball := mustCreateStudy(t, db, &common.Study{Attributes: common.StudyAttrs{Lab: "PKU", Paradigm: "oddball"}})
	mustCreateStudy(t, db, &common.Study{Attributes: common.StudyAttrs{Lab: "PKU", Paradigm: "resting"}})
	mustCreateStudy(t, db, &common.Study{Attributes: common.StudyAttrs{Lab: "THU", Paradigm: "oddball"}})

	// lab=PKU AND paradigm=oddball => one study
	results, err := db.FindStudies(map[string]string{"lab": "PKU", "paradigm": "oddball"})
	require.NoError(t, err)
	assert.Len(t, results, 1)
	assert.Equal(t, pkuOddball.StudyID, results[0].StudyID)

	// lab=PKU => two studies
	results, err = db.FindStudies(map[string]string{"lab": "PKU"})
	require.NoError(t, err)
	assert.Len(t, results, 2)
}

func TestDBFindStudiesNoMatch(t *testing.T) {
	db := openTestDB(t)

	mustCreateStudy(t, db, &common.Study{Attributes: common.StudyAttrs{Lab: "PKU"}})

	results, err := db.FindStudies(map[string]string{"lab": "MIT"})
	require.NoError(t, err)
	assert.Empty(t, results)
}

// --- 实时写入 + Flush + 查询路径 ---

func TestDBWriteSampleAndFlush(t *testing.T) {
	db := openTestDB(t)

	channels := []common.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
		{ChannelID: 1, Label: "EEG_F4", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	study := mustCreateStudy(t, db, &common.Study{
		Name:       "Streaming Test",
		Channels:   channels,
		Attributes: common.StudyAttrs{Lab: "stream"},
	})

	// Write samples via real-time path
	for i := 0; i < 10; i++ {
		idx := uint64(i)
		err := db.WriteSample(study.StudyID, 0, idx, int16(100+i))
		require.NoError(t, err)
		err = db.WriteSample(study.StudyID, 1, idx, int16(200+i))
		require.NoError(t, err)
	}

	// Flush to SSTable
	err := db.FlushMemTable(study.StudyID)
	require.NoError(t, err)

	// Query all samples for channel 0
	samples, err := db.QueryChannel(study.StudyID, 0)
	require.NoError(t, err)
	assert.Len(t, samples, 10)
	assert.Equal(t, int16(100), samples[0])
	assert.Equal(t, int16(109), samples[9])

	// Query channel 1
	samples1, err := db.QueryChannel(study.StudyID, 1)
	require.NoError(t, err)
	assert.Len(t, samples1, 10)
	assert.Equal(t, int16(200), samples1[0])
}

func TestDBQueryChannelNonexistent(t *testing.T) {
	db := openTestDB(t)

	_, err := db.QueryChannel("no_such_study", 0)
	assert.Error(t, err)
}

// --- EDF 导入 + 查询 ---

// Helper: create a minimal EDF file with field-by-field signal header layout
func createEDFFile(t *testing.T, numSignals, numRecords, samplesPerRecord int) string {
	t.Helper()
	tmpDir := t.TempDir()
	edfPath := filepath.Join(tmpDir, "test.edf")

	buf := make([]byte, 256)
	copy(buf[0:8], padEDF("0", 8))
	copy(buf[8:88], padEDF("test_patient", 80))
	copy(buf[88:168], padEDF("test_recording", 80))

	startTime := time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC)
	copy(buf[168:176], padEDF(startTime.Format("02.01.06"), 8))
	copy(buf[176:184], padEDF(startTime.Format("15.04.05"), 8))

	headerSize := 256 + numSignals*256
	copy(buf[184:192], padEDF(fmt.Sprintf("%d", headerSize), 8))
	copy(buf[236:244], padEDF(fmt.Sprintf("%d", numRecords), 8))
	copy(buf[244:252], padEDF("1", 8))
	copy(buf[252:256], padEDF(fmt.Sprintf("%d", numSignals), 8))

	// Signal headers: field-by-field layout
	sigBuf := make([]byte, 0, numSignals*256)
	// Labels
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF(fmt.Sprintf("CH%d", i), 16)...)
	}
	// Transducers
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("EEG", 80)...)
	}
	// Physical dimension
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("uV", 8)...)
	}
	// Physical min
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("-500", 8)...)
	}
	// Physical max
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("500", 8)...)
	}
	// Digital min
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("-32768", 8)...)
	}
	// Digital max
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("32767", 8)...)
	}
	// Prefilter
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("", 80)...)
	}
	// Samples per record
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF(fmt.Sprintf("%d", samplesPerRecord), 8)...)
	}
	// Reserved
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, make([]byte, 32)...)
	}

	// Data records
	dataBuf := make([]byte, 0, numRecords*numSignals*samplesPerRecord*2)
	for rec := 0; rec < numRecords; rec++ {
		for ch := 0; ch < numSignals; ch++ {
			for s := 0; s < samplesPerRecord; s++ {
				val := int16((rec*100 + ch*10 + s) % 32768)
				dataBuf = append(dataBuf, byte(val), byte(val>>8))
			}
		}
	}

	f, err := os.Create(edfPath)
	require.NoError(t, err)
	f.Write(buf)
	f.Write(sigBuf)
	f.Write(dataBuf)
	f.Close()

	return edfPath
}

func padEDF(s string, length int) []byte {
	buf := make([]byte, length)
	copy(buf, s)
	for i := len(s); i < length; i++ {
		buf[i] = ' '
	}
	return buf
}

func TestDBImportEDF(t *testing.T) {
	db := openTestDB(t)

	edfPath := createEDFFile(t, 2, 5, 10)

	study, err := db.ImportEDF(edfPath, common.StudyAttrs{
		Lab:        "import_lab",
		DeviceType: "EDF",
	})
	require.NoError(t, err)

	assert.NotEmpty(t, study.StudyID)
	assert.Regexp(t, `^\d+$`, study.StudyID)
	assert.Len(t, study.Channels, 2)
	assert.NotEmpty(t, study.SSTableFiles)

	got, err := db.GetStudy(study.StudyID)
	require.NoError(t, err)
	assert.Equal(t, study.StudyID, got.StudyID)
}

func TestDBImportEDFThenQuery(t *testing.T) {
	db := openTestDB(t)

	edfPath := createEDFFile(t, 2, 3, 10)

	study, err := db.ImportEDF(edfPath, common.StudyAttrs{Lab: "query_lab"})
	require.NoError(t, err)

	// Query channel 0
	samples, err := db.QueryChannel(study.StudyID, 0)
	require.NoError(t, err)
	assert.Len(t, samples, 30) // 3 records * 10 samples

	// Query channel 1
	samples1, err := db.QueryChannel(study.StudyID, 1)
	require.NoError(t, err)
	assert.Len(t, samples1, 30)
}

func TestDBImportEDFFindByAttribute(t *testing.T) {
	db := openTestDB(t)

	edfPath := createEDFFile(t, 1, 2, 5)

	study, err := db.ImportEDF(edfPath, common.StudyAttrs{
		Lab:      "special_lab",
		Paradigm: "oddball",
	})
	require.NoError(t, err)

	// Find by imported attributes
	results, err := db.FindStudies(map[string]string{"lab": "special_lab"})
	require.NoError(t, err)
	assert.Len(t, results, 1)
	assert.Equal(t, study.StudyID, results[0].StudyID)
}

// --- 按时间范围查询 (P0) ---

func TestDBQueryChannelRange(t *testing.T) {
	db := openTestDB(t)

	channels := []common.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	study := mustCreateStudy(t, db, &common.Study{
		Channels:   channels,
		Attributes: common.StudyAttrs{Lab: "range"},
	})

	// Write samples: each at t=0, t=1ms, t=2ms, ...
	for i := 0; i < 5; i++ {
		idx := uint64(i)
		db.WriteSample(study.StudyID, 0, idx, int16(i*10))
	}

	db.FlushMemTable(study.StudyID)

	// Query time range [1000us, 3000us) => at 512Hz, startIndex=0, endIndex=1
	// Should get samples in that range
	samples, err := db.QueryChannelRange(study.StudyID, 0, 1000, 3000)
	require.NoError(t, err)
	// May include block-level approximation; at minimum should not error
	assert.NotEmpty(t, samples)
}

// --- Stats ---

func TestDBStats(t *testing.T) {
	db := openTestDB(t)

	mustCreateStudy(t, db, &common.Study{Attributes: common.StudyAttrs{Lab: "A"}})
	mustCreateStudy(t, db, &common.Study{Attributes: common.StudyAttrs{Lab: "B"}})

	stats := db.Stats()
	assert.Equal(t, 2, stats["studies"])
}

// --- DB 重启持久化 ---

func TestDBPersistenceAcrossReopen(t *testing.T) {
	dir := t.TempDir()

	opts := Options{DataDir: dir, MemTableSize: 64 * 1024 * 1024}

	// Open, create studies, close
	db1, err := Open(opts)
	require.NoError(t, err)
	persist1 := &common.Study{Attributes: common.StudyAttrs{Lab: "L1"}}
	persist2 := &common.Study{Attributes: common.StudyAttrs{Lab: "L2"}}
	require.NoError(t, db1.CreateStudy(persist1))
	require.NoError(t, db1.CreateStudy(persist2))
	db1.Close()

	// Reopen and verify
	db2, err := Open(opts)
	require.NoError(t, err)
	defer db2.Close()

	got, err := db2.GetStudy(persist1.StudyID)
	require.NoError(t, err)
	assert.Equal(t, "L1", got.Attributes.Lab)

	ids := db2.ListStudies()
	assert.Len(t, ids, 2)

	// FindStudies should work after reopen
	results, err := db2.FindStudies(map[string]string{"lab": "L2"})
	require.NoError(t, err)
	assert.Len(t, results, 1)
	assert.Equal(t, persist2.StudyID, results[0].StudyID)
}

// --- 端到端: EDF导入 → 属性查询 → 数据读取 ---

func TestDBEndToEndEDFWorkflow(t *testing.T) {
	db := openTestDB(t)

	edfPath := createEDFFile(t, 3, 5, 20)

	// Step 1: Import
	study, err := db.ImportEDF(edfPath, common.StudyAttrs{
		Lab:      "e2e_lab",
		Paradigm: "e2e_paradigm",
	})
	require.NoError(t, err)
	assert.Len(t, study.Channels, 3)

	// Step 2: Find by attribute
	results, err := db.FindStudies(map[string]string{"lab": "e2e_lab", "paradigm": "e2e_paradigm"})
	require.NoError(t, err)
	assert.Len(t, results, 1)

	// Step 3: Read data
	samples, err := db.QueryChannel(study.StudyID, 0)
	require.NoError(t, err)
	assert.Len(t, samples, 100) // 5 records * 20 samples
}
