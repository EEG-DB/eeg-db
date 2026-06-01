package ingest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/go-edflib"
	"github.com/eegdb/eegdb/pkg/sstable"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// createTestSSTable creates a simple SSTable with known data for export testing
func createTestSSTable(t *testing.T, dir string, channels []common.ChannelDef, samplesPerCh int) string {
	t.Helper()
	path := filepath.Join(dir, "test.eegs")

	writer, err := sstable.NewWriter(path, common.DefaultBlockDurationMs)
	require.NoError(t, err)

	err = writer.WriteChannelDirectory(channels)
	require.NoError(t, err)

	// Write one block with all samples
	chunks := make([]common.ColumnChunk, len(channels))
	for i, ch := range channels {
		samples := make([]int16, samplesPerCh)
		for j := range samples {
			samples[j] = int16((i+1)*1000 + j)
		}
		chunks[i] = common.ColumnChunk{
			ChannelID: ch.ChannelID,
			DataType:  common.DataTypeADC_RAW_INT16,
			Samples:   samples,
		}
	}

	blockStartUs := int64(1705312200 * 1e6) // 2024-01-15 10:30:00 UTC
	err = writer.WriteBlock(blockStartUs, chunks)
	require.NoError(t, err)

	err = writer.Close()
	require.NoError(t, err)

	return path
}

// TestEDFExportBasic verifies basic EDF export functionality
func TestEDFExportBasic(t *testing.T) {
	tmpDir := t.TempDir()

	channels := []common.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 10, PhysicalMin: -500, PhysicalMax: 500, DigitalMin: -32768, DigitalMax: 32767},
		{ChannelID: 1, Label: "EEG_F4", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 10, PhysicalMin: -500, PhysicalMax: 500, DigitalMin: -32768, DigitalMax: 32767},
	}

	sstablePath := createTestSSTable(t, tmpDir, channels, 30)

	study := &common.Study{
		StudyID:      "export_test",
		PatientID:    "P001",
		Channels:     channels,
		SSTableFiles: []common.SSTableRef{{FilePath: sstablePath}},
	}

	// Export
	exporter := NewEDFExporter()
	exportedPath := filepath.Join(tmpDir, "exported.edf")
	result, err := exporter.Export(study, exportedPath)
	require.NoError(t, err)
	assert.Equal(t, 2, result.NumChannels)
	assert.Greater(t, result.NumRecords, 0)

	// Verify file exists
	stat, err := os.Stat(exportedPath)
	require.NoError(t, err)
	assert.Greater(t, stat.Size(), int64(256+2*256)) // Header + signal headers

	// Verify via EDFlib
	r, err := edflib.OpenRead(exportedPath, false)
	require.NoError(t, err)
	defer r.Close()
	hdr := r.Header()
	assert.Equal(t, 2, hdr.NumSignals)
	assert.Equal(t, "P001", hdr.PatientCode)
	assert.Equal(t, "EEG_F3", strings.TrimSpace(hdr.Signals[0].Label))
	assert.Equal(t, "EEG_F4", strings.TrimSpace(hdr.Signals[1].Label))

	s0, err := r.ReadRecordDigital(0)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(s0), 10)
	assert.Equal(t, int16(1000), s0[0])
}

// TestEDFExportNormalizesBDFDigitalRange ensures BDF-style digital min/max are clamped for EDF export.
func TestEDFExportNormalizesBDFDigitalRange(t *testing.T) {
	tmpDir := t.TempDir()

	channels := []common.ChannelDef{
		{ChannelID: 0, Label: "CH0", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 10, PhysicalMin: -500, PhysicalMax: 500, DigitalMin: -32768, DigitalMax: 32767},
		{ChannelID: 1, Label: "CH1", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 10, PhysicalMin: -500, PhysicalMax: 500, DigitalMin: -8388608, DigitalMax: 8388607},
	}

	sstablePath := createTestSSTable(t, tmpDir, channels, 10)
	study := &common.Study{
		StudyID:      "bdf_meta",
		Channels:     channels,
		SSTableFiles: []common.SSTableRef{{FilePath: sstablePath}},
	}

	exportedPath := filepath.Join(tmpDir, "out.edf")
	_, err := NewEDFExporter().Export(study, exportedPath)
	require.NoError(t, err)

	r, err := edflib.OpenRead(exportedPath, false)
	require.NoError(t, err)
	defer r.Close()
	assert.Equal(t, -32768, r.Header().Signals[1].DigitalMin)
	assert.Equal(t, 32767, r.Header().Signals[1].DigitalMax)
}

// TestEDFExportRoundTrip verifies that data exported to EDF can be re-imported
// and the original values are preserved.
func TestEDFExportRoundTrip(t *testing.T) {
	tmpDir := t.TempDir()

	channels := []common.ChannelDef{
		{ChannelID: 0, Label: "CH0", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 10, PhysicalMin: -500, PhysicalMax: 500, DigitalMin: -32768, DigitalMax: 32767},
		{ChannelID: 1, Label: "CH1", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 10, PhysicalMin: -500, PhysicalMax: 500, DigitalMin: -32768, DigitalMax: 32767},
	}

	sstablePath := createTestSSTable(t, tmpDir, channels, 20)

	study := &common.Study{
		StudyID:      "roundtrip",
		Channels:     channels,
		SSTableFiles: []common.SSTableRef{{FilePath: sstablePath}},
	}

	// Export
	exporter := NewEDFExporter()
	exportedPath := filepath.Join(tmpDir, "roundtrip.edf")
	_, err := exporter.Export(study, exportedPath)
	require.NoError(t, err)

	// Re-import using existing EDFImporter
	importer := NewEDFImporter(tmpDir)
	result, err := importer.Import(exportedPath, "reimported", common.StudyAttrs{})
	require.NoError(t, err)
	assert.Equal(t, 2, result.NumChannels)

	// Read the re-imported SSTable and compare
	reader, err := sstable.NewReader(result.SSTablePath)
	require.NoError(t, err)
	defer reader.Close()

	// Read original data
	origReader, err := sstable.NewReader(sstablePath)
	require.NoError(t, err)
	defer origReader.Close()

	for _, ch := range channels {
		origSamples, err := origReader.ReadChannel(ch.ChannelID)
		require.NoError(t, err)

		reimportedSamples, err := reader.ReadChannel(ch.ChannelID)
		require.NoError(t, err)

		// Compare (may have padding at end due to record alignment)
		compareLen := min(len(origSamples), len(reimportedSamples))
		for i := 0; i < compareLen; i++ {
			assert.Equal(t, origSamples[i], reimportedSamples[i],
				"channel %d sample %d mismatch", ch.ChannelID, i)
		}
	}
}

func TestEDFExportNoChannels(t *testing.T) {
	exporter := NewEDFExporter()
	study := &common.Study{
		StudyID:      "empty",
		Channels:     []common.ChannelDef{},
		SSTableFiles: []common.SSTableRef{{FilePath: "dummy.eegs"}},
	}
	_, err := exporter.Export(study, "test.edf")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "no channels")
}

func TestEDFExportNoSSTables(t *testing.T) {
	exporter := NewEDFExporter()
	study := &common.Study{
		StudyID: "empty",
		Channels: []common.ChannelDef{
			{ChannelID: 0, Label: "CH1"},
		},
		SSTableFiles: []common.SSTableRef{},
	}
	_, err := exporter.Export(study, "test.edf")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "no SSTable files")
}

func TestEDFExportInvalidSSTable(t *testing.T) {
	exporter := NewEDFExporter()
	study := &common.Study{
		StudyID: "bad",
		Channels: []common.ChannelDef{
			{ChannelID: 0, Label: "CH1"},
		},
		SSTableFiles: []common.SSTableRef{{FilePath: "nonexistent.eegs"}},
	}
	_, err := exporter.Export(study, "test.edf")
	assert.Error(t, err)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
