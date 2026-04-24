package ingest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eegdb/eegdb/pkg/common"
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

	// Verify we can parse the exported EDF header
	file, err := os.Open(exportedPath)
	require.NoError(t, err)
	defer file.Close()

	// Read main header (256 bytes)
	mainHeader := make([]byte, 256)
	_, err = file.Read(mainHeader)
	require.NoError(t, err)

	// Verify version
	version := parseEDFString(mainHeader[0:8])
	assert.Equal(t, "0", version)

	// Verify patient ID
	patientID := parseEDFString(mainHeader[8:88])
	assert.Equal(t, "P001", patientID)

	// Verify recording ID (study ID)
	recordingID := parseEDFString(mainHeader[88:168])
	assert.Equal(t, "export_test", recordingID)

	// Verify number of signals
	numSignals := parseEDFInt(mainHeader[252:256])
	assert.Equal(t, 2, numSignals)

	// Verify number of data records
	numRecords := parseEDFInt(mainHeader[236:244])
	assert.Greater(t, numRecords, 0)

	// Read signal headers
	sigBuf := make([]byte, 2*256)
	_, err = file.Read(sigBuf)
	require.NoError(t, err)

	// Verify labels
	label0 := parseEDFString(sigBuf[0:16])
	label1 := parseEDFString(sigBuf[16:32])
	assert.Equal(t, "EEG_F3", label0)
	assert.Equal(t, "EEG_F4", label1)

	// Read data and verify first few samples
	// Data records: interleaved by channel, each sample is 2 bytes little-endian
	dataStart := int64(256 + 2*256)
	_, err = file.Seek(dataStart, 0)
	require.NoError(t, err)

	// First record: CH0 all samples, then CH1 all samples
	sampleBuf := make([]byte, 2)

	// CH0 samples in first record
	for i := 0; i < 10; i++ {
		_, err = file.Read(sampleBuf)
		require.NoError(t, err)
		sample := int16(sampleBuf[0]) | int16(sampleBuf[1])<<8
		assert.Equal(t, int16(1000+i), sample, "CH0 sample %d", i)
	}

	// CH1 first sample in first record
	_, err = file.Read(sampleBuf)
	require.NoError(t, err)
	secondSample := int16(sampleBuf[0]) | int16(sampleBuf[1])<<8
	assert.Equal(t, int16(2000), secondSample) // (1+1)*1000 + 0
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
