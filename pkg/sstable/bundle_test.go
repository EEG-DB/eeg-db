package sstable

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/compress"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriterBundleInt16RoundTrip(t *testing.T) {
	const n = 2500
	samples := make([][]int16, 4)
	for ch := 0; ch < 4; ch++ {
		samples[ch] = make([]int16, n)
		for i := range samples[ch] {
			tm := float64(i) / float64(n)
			samples[ch][i] = int16(int16(ch)*100 + int16(math.Round(20*math.Sin(2*math.Pi*8*tm+float64(ch)))))
		}
	}
	chunks := make([]common.ColumnChunk, 4)
	for ch := 0; ch < 4; ch++ {
		chunks[ch] = common.ColumnChunk{
			ChannelID:  uint16(ch),
			DataType:   common.DataTypeADC_RAW_INT16,
			StartIndex: 0,
			Samples:    samples[ch],
		}
	}
	channels := make([]common.ChannelDef, 4)
	for ch := 0; ch < 4; ch++ {
		channels[ch] = common.ChannelDef{
			ChannelID:  uint16(ch),
			Label:      "EEG",
			DataType:   common.DataTypeADC_RAW_INT16,
			SampleRate: 250,
		}
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "bundle.edb")
	w, err := NewWriterWithCodec(path, 10000, compress.BlockCodecFLAC)
	require.NoError(t, err)
	require.NoError(t, w.WriteChannelDirectory(channels))
	require.NoError(t, w.WriteBlock(0, chunks))
	require.NoError(t, w.Close())

	r, err := NewReader(path)
	require.NoError(t, err)
	defer r.Close()

	for ch := 0; ch < 4; ch++ {
		got, err := r.ReadChannel(uint16(ch))
		require.NoError(t, err, "ch %d", ch)
		assert.Equal(t, samples[ch], got)
	}

	// Partial range within block should match full decode slice.
	midStart, midEnd := uint64(600), uint64(1200)
	for ch := 0; ch < 4; ch++ {
		full, err := r.ReadChannelByIndex(uint16(ch), 0, n)
		require.NoError(t, err)
		part, err := r.ReadChannelByIndex(uint16(ch), midStart, midEnd)
		require.NoError(t, err)
		assert.Equal(t, full[midStart:midEnd], part)
	}
}

func TestWriterMultiChannelRiceBundleManyChannelsRoundTrip(t *testing.T) {
	const (
		n  = 1500
		ch = 12
	)
	samples := make([][]int16, ch)
	chunks := make([]common.ColumnChunk, ch)
	channels := make([]common.ChannelDef, ch)
	for c := 0; c < ch; c++ {
		samples[c] = make([]int16, n)
		for i := range samples[c] {
			base := int16(500 + i/8 + (i%11 - 5))
			samples[c][i] = base + int16(c*2+(i+c)%4)
		}
		chunks[c] = common.ColumnChunk{
			ChannelID:  uint16(c),
			DataType:   common.DataTypeADC_RAW_INT16,
			StartIndex: 0,
			Samples:    samples[c],
		}
		channels[c] = common.ChannelDef{
			ChannelID:  uint16(c),
			Label:      "EEG",
			DataType:   common.DataTypeADC_RAW_INT16,
			SampleRate: 500,
		}
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "mcrice-bundle.edb")
	w, err := NewWriterWithCodec(path, 10000, compress.BlockCodecBest)
	require.NoError(t, err)
	require.NoError(t, w.WriteChannelDirectory(channels))
	require.NoError(t, w.WriteBlock(0, chunks))
	require.NoError(t, w.Close())

	r, err := NewReader(path)
	require.NoError(t, err)
	defer r.Close()

	for c := 0; c < ch; c++ {
		got, err := r.ReadChannel(uint16(c))
		require.NoError(t, err, "ch %d", c)
		assert.Equal(t, samples[c], got)
		part, err := r.ReadChannelByIndex(uint16(c), 300, 600)
		require.NoError(t, err, "ch %d", c)
		assert.Equal(t, samples[c][300:600], part)
	}
}
