package db

import (
	"testing"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChunkIteratorWindows(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &common.Study{
		Channels: []common.ChannelDef{
			{ChannelID: 0, Label: "F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	})
	for i := uint64(0); i < 10; i++ {
		require.NoError(t, db.WriteSample(study.StudyID, 0, i, int16(i)))
	}
	require.NoError(t, db.FlushMemTable(study.StudyID))

	it, err := NewChunkIterator(db, study.StudyID, 0, 0, 10, 4, 4)
	require.NoError(t, err)

	var chunks []Chunk
	for {
		c, ok, err := it.Next()
		require.NoError(t, err)
		if !ok {
			break
		}
		chunks = append(chunks, c)
	}
	require.Len(t, chunks, 3)
	assert.Equal(t, uint64(0), chunks[0].StartIndex)
	assert.Equal(t, []int16{0, 1, 2, 3}, chunks[0].Samples)
}

func TestQueryChannelsByIndexPhysical(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &common.Study{
		Channels: []common.ChannelDef{
			{ChannelID: 0, Label: "F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512, PhysicalMin: -500, PhysicalMax: 500},
			{ChannelID: 1, Label: "F4", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512, PhysicalMin: -500, PhysicalMax: 500},
		},
	})
	require.NoError(t, db.WriteSample(study.StudyID, 0, 0, 0))
	require.NoError(t, db.WriteSample(study.StudyID, 1, 0, 1000))
	require.NoError(t, db.FlushMemTable(study.StudyID))

	results, err := db.QueryChannelsByIndex(study.StudyID, []uint16{0, 1}, 0, 2, true)
	require.NoError(t, err)
	require.Len(t, results, 2)
	phys0, ok := results[0].Samples.([]float64)
	require.True(t, ok)
	assert.InDelta(t, 0, phys0[0], 0.01)
}

func TestPhysicalConversion(t *testing.T) {
	phys := common.Int16SamplesToPhysical([]int16{0}, -500, 500)
	assert.InDelta(t, 0, phys[0], 0.01)
	max := common.StorageInt16ToPhysical(32767, -500, 500)
	assert.InDelta(t, 500, max, 0.5)
}
