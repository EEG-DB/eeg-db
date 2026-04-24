package sstable

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReaderChannels(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.eegs")

	channels := []common.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", Type: "EEG", Unit: "uV", SampleRate: 512},
		{ChannelID: 1, Label: "EEG_F4", Type: "EEG", Unit: "mV", SampleRate: 256},
		{ChannelID: 2, Label: "EEG_Cz", Type: "EEG", Unit: "uV", SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)
	writer.WriteBlock(0, []common.ColumnChunk{
		{ChannelID: 0, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{1, 2, 3}},
		{ChannelID: 1, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{4, 5, 6}},
		{ChannelID: 2, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{7, 8, 9}},
	})
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	chs := reader.Channels()
	assert.Len(t, chs, 3)
	assert.Equal(t, "EEG_F3", chs[0].Label)
	assert.Equal(t, "EEG_F4", chs[1].Label)
	assert.Equal(t, "EEG_Cz", chs[2].Label)
	assert.Equal(t, "uV", chs[0].Unit)
	assert.Equal(t, "mV", chs[1].Unit)
}

func TestReaderTimeRange(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.eegs")

	channels := []common.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)

	// Block 1: minTime=1000000, maxTime=1999999
	writer.WriteBlock(1000000, []common.ColumnChunk{
		{ChannelID: 0, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{1, 2, 3}},
	})
	// Block 2: minTime=2000000, maxTime=2999999
	writer.WriteBlock(2000000, []common.ColumnChunk{
		{ChannelID: 0, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{4, 5, 6}},
	})
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	tr := reader.TimeRange()
	// TimeRange uses MicroToTime to convert header min/max time
	// MaxTime = 2000000 + 1000*1000 = 3000000
	assert.Equal(t, common.MicroToTime(1000000), tr.Start)
	assert.Equal(t, common.MicroToTime(3000000), tr.End)
}

func TestReaderReadChannelRange(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.eegs")

	channels := []common.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)

	// Block 1 at time 1000000
	writer.WriteBlock(1000000, []common.ColumnChunk{
		{ChannelID: 0, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{10, 20, 30}},
	})
	// Block 2 at time 2000000
	writer.WriteBlock(2000000, []common.ColumnChunk{
		{ChannelID: 0, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{40, 50, 60}},
	})
	// Block 3 at time 3000000
	writer.WriteBlock(3000000, []common.ColumnChunk{
		{ChannelID: 0, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{70, 80, 90}},
	})
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	// Query range covering blocks 1 and 2
	samples, err := reader.ReadChannelRange(0, 1000000, 2500000)
	require.NoError(t, err)
	// P0 approximation: returns full blocks within range
	assert.Contains(t, samples, int16(10))
	assert.Contains(t, samples, int16(40))
}

func TestReaderReadChannelRangeNoOverlap(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.eegs")

	channels := []common.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)
	writer.WriteBlock(1000000, []common.ColumnChunk{
		{ChannelID: 0, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{1, 2, 3}},
	})
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	// Query range that doesn't overlap with any block
	samples, err := reader.ReadChannelRange(0, 5000000, 6000000)
	require.NoError(t, err)
	assert.Empty(t, samples)
}

func TestReaderReadChannelNotFound(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.eegs")

	channels := []common.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)
	writer.WriteBlock(0, []common.ColumnChunk{
		{ChannelID: 0, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{1, 2, 3}},
	})
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	// Query non-existent channel
	_, err = reader.ReadChannel(99)
	assert.Error(t, err)
}

func TestReaderBlockCount(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.eegs")

	channels := []common.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)

	for i := 0; i < 5; i++ {
		writer.WriteBlock(int64(i)*1000000, []common.ColumnChunk{
			{ChannelID: 0, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{1, 2, 3}},
		})
	}
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	assert.Equal(t, 5, reader.BlockCount())
}

func TestReaderNonexistentFile(t *testing.T) {
	_, err := NewReader("/nonexistent/path/file.eegs")
	assert.Error(t, err)
}

func TestReaderCloseNoFile(t *testing.T) {
	r := &Reader{}
	err := r.Close()
	assert.NoError(t, err)
}

func TestFindBlockIndex(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.eegs")

	channels := []common.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	// Use blockDurationMs=1000, so each block spans 1 second (1000000 us)
	// Create blocks with non-overlapping time ranges
	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)

	// Block 0: [1000000, 2000000]
	writer.WriteBlock(1000000, []common.ColumnChunk{
		{ChannelID: 0, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{1, 2, 3}},
	})
	// Block 1: [2000000, 3000000]
	writer.WriteBlock(2000000, []common.ColumnChunk{
		{ChannelID: 0, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{4, 5, 6}},
	})
	// Block 2: [3000000, 4000000]
	writer.WriteBlock(3000000, []common.ColumnChunk{
		{ChannelID: 0, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{7, 8, 9}},
	})
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	// findBlockIndex uses binary search: finds first block where MaxTime > targetTime
	// targetTime=500000: all blocks have MaxTime > 500000, returns 0
	idx := reader.findBlockIndex(500000)
	assert.Equal(t, 0, idx)

	// targetTime=1500000: block 0 MaxTime=2000000 > 1500000, returns 0
	idx = reader.findBlockIndex(1500000)
	assert.Equal(t, 0, idx)

	// targetTime=2500000: block 0 MaxTime=2000000 <= 2500000, block 1 MaxTime=3000000 > 2500000, returns 1
	idx = reader.findBlockIndex(2500000)
	assert.Equal(t, 1, idx)

	// targetTime=3500000: block 0,1 MaxTime <= 3500000, block 2 MaxTime=4000000 > 3500000, returns 2
	idx = reader.findBlockIndex(3500000)
	assert.Equal(t, 2, idx)

	// targetTime=5000000: all blocks have MaxTime <= 5000000, returns 3
	idx = reader.findBlockIndex(5000000)
	assert.Equal(t, 3, idx)
}

func TestReaderDecompressUnsupportedAlgo(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.eegs")

	channels := []common.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)
	writer.WriteBlock(0, []common.ColumnChunk{
		{ChannelID: 0, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{1, 2, 3}},
	})
	writer.Close()

	// Manually corrupt the compression algorithm byte
	data, err := os.ReadFile(path)
	require.NoError(t, err)

	// Find and corrupt the CompressAlgo byte in the chunk header
	// Chunk header starts at offset: FileHeader(64) + ChannelDir(256) + BlockHeader(32)
	chunkHeaderOffset := 64 + 256 + 32
	if chunkHeaderOffset+3 < len(data) {
		// CompressAlgo is at offset+3 within chunk header
		data[chunkHeaderOffset+3] = 0xFF // unsupported algo
		os.WriteFile(path, data, 0644)
	}

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	_, err = reader.ReadChannel(0)
	assert.Error(t, err)
	// Error could be CRC mismatch or unsupported compression, either is valid
}

func TestReaderChannelsMultiple(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.eegs")

	channels := []common.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", Type: "EEG", SampleRate: 512},
		{ChannelID: 1, Label: "EOG_L", Type: "EOG", SampleRate: 256},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)
	writer.WriteBlock(0, []common.ColumnChunk{
		{ChannelID: 0, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{100}},
		{ChannelID: 1, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{200}},
	})
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	chs := reader.Channels()
	assert.Len(t, chs, 2)
	assert.Equal(t, "EEG", chs[0].Type)
	assert.Equal(t, "EOG", chs[1].Type)
}

func TestReaderTimeRangeSingleBlock(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.eegs")

	channels := []common.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)
	writer.WriteBlock(5000000, []common.ColumnChunk{
		{ChannelID: 0, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{1, 2, 3}},
	})
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	tr := reader.TimeRange()
	assert.Equal(t, common.MicroToTime(5000000), tr.Start)
	// MaxTime = 5000000 + 1000*1000 = 6000000
	assert.Equal(t, common.MicroToTime(6000000), tr.End)
}

func TestReaderTimeRangeMultipleBlocks(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.eegs")

	channels := []common.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)
	writer.WriteBlock(1000000, []common.ColumnChunk{
		{ChannelID: 0, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{1, 2, 3}},
	})
	writer.WriteBlock(9000000, []common.ColumnChunk{
		{ChannelID: 0, DataType: common.DataTypeADC_RAW_INT16, Samples: []int16{4, 5, 6}},
	})
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	tr := reader.TimeRange()
	duration := tr.End.Sub(tr.Start)
	assert.True(t, duration > 0)
	// Block 0: [1000000, 2000000], Block 1: [9000000, 10000000]
	// Duration = 10000000 - 1000000 = 9000000 us = 9 seconds
	assert.Equal(t, 9*time.Second, duration)
}
