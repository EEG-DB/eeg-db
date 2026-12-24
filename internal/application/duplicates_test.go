package application

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	storage "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/stretchr/testify/require"
)

func duplicateDB(t *testing.T) (*storage.Database, TCPServices) {
	t.Helper()
	db, err := storage.OpenDatabase(storage.DatabaseOptions{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db, TCPServices{StudyService: db, SignalReadService: db}
}

func TestDuplicateGroupsSeparateFilesSignalsAndMissingData(t *testing.T) {
	db, services := duplicateDB(t)
	ctx := context.Background()
	file := strings.Repeat("ab", 32)
	ch := storage.ChannelDef{Label: "C3", Type: "EEG", Unit: "uV", DataType: storage.DataTypeADC_RAW_INT16,
		SampleRate: 256, PhysicalMin: -50, PhysicalMax: 50, DigitalMin: -32768, DigitalMax: 32767}
	ids := []string{"a", "b", "c", "gap", "rate", "scale", "empty", "empty2"}
	for i, id := range ids {
		study := &storage.Study{StudyID: id, Name: id, PatientID: id, RecordStartTime: time.Unix(int64(i), 0),
			Channels: []storage.ChannelDef{ch}, SourceFile: &storage.SourceFileMetadata{SHA256: "invalid"}}
		switch id {
		case "a":
			study.SourceFile.SHA256 = file
		case "b":
			study.SourceFile.SHA256 = strings.ToUpper(file)
		case "c":
			study.SourceFile = nil
		case "rate":
			study.Channels[0].SampleRate++
		case "scale":
			study.Channels[0].PhysicalMax++
		}
		require.NoError(t, db.CreateStudy(ctx, study))
		if strings.HasPrefix(id, "empty") {
			continue
		}
		values := []int16{5, -7}
		if id == "b" {
			values[0]++
		}
		_, err := db.WriteContinuousBatch(ctx, id, 0, 0, storage.SampleBatch{DataType: ch.DataType, Int16: values})
		require.NoError(t, err)
		start := uint64(5)
		if id == "gap" {
			start++
		}
		_, err = db.WriteContinuousBatch(ctx, id, 0, start, storage.SampleBatch{DataType: ch.DataType, Int16: []int16{9}})
		require.NoError(t, err)
	}
	require.NoError(t, db.FlushMemTable(ctx, "c"))
	report, err := CheckDuplicates(ctx, services, ids, "", 18)
	require.NoError(t, err)
	require.Equal(t, []DuplicateGroup{{SHA256: file, StudyIDs: []string{"a", "b"}}}, report.FileDuplicates)
	const golden = "0c4461384b1eb9cc39f408749ac73873b3ee3511804cc83fe465295af7e5d152"
	require.Equal(t, []DuplicateGroup{{SHA256: golden, StudyIDs: []string{"a", "c"}}}, report.SignalDuplicates)
	require.Empty(t, report.Fingerprints[3].SourceSHA256)
	_, err = CheckDuplicates(ctx, services, ids, "signal", 17)
	require.ErrorIs(t, err, storage.ErrLimitExceeded)
	filesOnly, err := CheckDuplicates(ctx, services, ids, "file", 1)
	require.NoError(t, err)
	require.Equal(t, report.FileDuplicates, filesOnly.FileDuplicates)
	require.Empty(t, filesOnly.Fingerprints[0].SignalSHA256)
	_, err = CheckDuplicates(ctx, services, []string{"a", "a"}, "both", 0)
	require.ErrorIs(t, err, storage.ErrInvalidArgument)
	_, err = CheckDuplicates(ctx, services, make([]string, 33), "both", 0)
	require.ErrorIs(t, err, storage.ErrInvalidArgument)
}

func TestFingerprintPreservesTypedSamplesAndChecksToken(t *testing.T) {
	db, services := duplicateDB(t)
	ctx := context.Background()
	values := []any{make([]int16, 65537), []int32{-8388608, 8388607}, []float32{-0.5}, []float64{math.Copysign(0, -1)}, []int64{math.MaxInt64}}
	study := &storage.Study{StudyID: "mixed"}
	for i := len(values) - 1; i >= 0; i-- {
		study.Channels = append(study.Channels, storage.ChannelDef{ChannelID: uint16(i), DataType: uint8(i + 1), SampleRate: float64(i+1) * 256})
	}
	require.NoError(t, db.CreateStudy(ctx, study))
	for i, v := range values {
		batch, err := storage.NewSampleBatch(uint8(i+1), v)
		require.NoError(t, err)
		_, err = db.WriteContinuousBatch(ctx, "mixed", uint16(i), uint64(i), batch)
		require.NoError(t, err)
	}
	var starts []uint64
	fp, err := Fingerprint(ctx, services, "mixed", func(cid uint16, start uint64, b storage.SampleBatch) error {
		starts = append(starts, start)
		if cid == 0 {
			require.LessOrEqual(t, b.Count(), 65536)
		} else {
			require.Equal(t, values[cid], b.Values())
		}
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, []uint64{0, 65536, 1, 2, 3, 4}, starts)
	require.Equal(t, uint64(65542), fp.Samples)
	require.NotEmpty(t, fp.TransferToken)
	stop := errors.New("stop")
	_, err = Fingerprint(ctx, services, "mixed", func(uint16, uint64, storage.SampleBatch) error { return stop })
	require.ErrorIs(t, err, stop)
	_, err = Fingerprint(ctx, services, "mixed", func(cid uint16, start uint64, b storage.SampleBatch) error {
		if start == 0 {
			return db.WriteSample(ctx, "mixed", 0, 0, 1)
		}
		return nil
	})
	require.ErrorIs(t, err, ErrStudyChanged)
}
