package ingest

import (
	"testing"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEDFImportDynamicBlockSingleWhenUnderMax(t *testing.T) {
	outputDir := t.TempDir()
	edfPath := mustCreateTestEDF(t, 2, 3, 10) // 3s total, 1s records

	importer := NewEDFImporter(outputDir, 10000, eegcodec.BlockCodecBest, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())
	result, err := importer.Import(edfPath, "one_block", common.StudyAttrs{})
	require.NoError(t, err)
	assert.Equal(t, 1, result.NumBlocks)
}

func TestEDFImportDynamicBlockSplitsAtMax(t *testing.T) {
	outputDir := t.TempDir()
	edfPath := mustCreateTestEDF(t, 2, 3, 10)

	importer := NewEDFImporter(outputDir, 1000, eegcodec.BlockCodecBest, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())
	result, err := importer.Import(edfPath, "three_blocks", common.StudyAttrs{})
	require.NoError(t, err)
	assert.Equal(t, 3, result.NumBlocks)
}
