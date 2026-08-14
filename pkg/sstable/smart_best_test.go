package sstable

import (
	"testing"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/stretchr/testify/require"
)

func TestSmartBestReusesStableChunkWinnerAndDetectsDrift(t *testing.T) {
	w := &Writer{
		blockCodec:  eegcodec.BlockCodecBest,
		lossyCodec:  eegcodec.LossyCodecNone,
		smartChunks: make(map[uint16]smartChunkChoice),
	}
	stable := domain.ColumnChunk{ChannelID: 3, DataType: domain.DataTypeADC_RAW_INT16, Samples: make([]int16, 2048)}
	for i := range stable.Samples {
		stable.Samples[i] = int16(i / 8)
	}
	_, reuse := w.preferredChunkAlgorithm(stable)
	require.False(t, reuse)
	w.observeChunkAlgorithm(stable, 0x13, false)
	algo, reuse := w.preferredChunkAlgorithm(stable)
	require.True(t, reuse)
	require.Equal(t, uint8(0x13), algo)

	drifted := stable
	drifted.Samples = make([]int16, len(stable.Samples))
	for i := range drifted.Samples {
		drifted.Samples[i] = int16((i*7919)%65535 - 32768)
	}
	_, reuse = w.preferredChunkAlgorithm(drifted)
	require.False(t, reuse)
}

func TestBundleProfileDetectsCrossChannelSimilarity(t *testing.T) {
	base := make([]int16, 4096)
	close := make([]int16, 4096)
	far := make([]int16, 4096)
	for i := range base {
		base[i] = int16(i/4 + (i%11)*2)
		close[i] = base[i] + int16(i%3)
		far[i] = int16((i*3571)%65535 - 32768)
	}
	closeProfile := profileBundle([]int{0, 1}, []domain.ColumnChunk{
		{DataType: domain.DataTypeADC_RAW_INT16, Samples: base},
		{DataType: domain.DataTypeADC_RAW_INT16, Samples: close},
	})
	farProfile := profileBundle([]int{0, 1}, []domain.ColumnChunk{
		{DataType: domain.DataTypeADC_RAW_INT16, Samples: base},
		{DataType: domain.DataTypeADC_RAW_INT16, Samples: far},
	})
	require.Less(t, closeProfile.crossPermille, farProfile.crossPermille)
}
