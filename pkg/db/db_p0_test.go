package db

import (
	"testing"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDBWALRecoveryOnReopen verifies unflushed WAL data survives close/reopen.
func TestDBWALRecoveryOnReopen(t *testing.T) {
	dir := t.TempDir()
	opts := Options{
		DataDir:          dir,
		MemTableSize:     64 * 1024 * 1024,
		FlushInterval:    0,
		SkipFlushOnClose: true,
	}

	db1, err := Open(opts)
	require.NoError(t, err)

	channels := []common.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
	}
	require.NoError(t, db1.CreateStudy(&common.Study{
		StudyID:  "wal_recover",
		Name:     "WAL Recover",
		Channels: channels,
	}))

	for i := 0; i < 5; i++ {
		require.NoError(t, db1.WriteSample("wal_recover", 0, uint64(i), int16(10+i)))
	}
	require.NoError(t, db1.Close())

	db2, err := Open(opts)
	require.NoError(t, err)
	defer db2.Close()

	samples, err := db2.QueryChannel("wal_recover", 0)
	require.NoError(t, err)
	require.Len(t, samples, 5)
	assert.Equal(t, int16(10), samples[0])
	assert.Equal(t, int16(14), samples[4])
}

// TestDBWriteSampleBatchAndFlush exercises batch write + flush + query.
func TestDBWriteSampleBatchAndFlush(t *testing.T) {
	db := openTestDB(t)

	require.NoError(t, db.CreateStudy(&common.Study{
		StudyID: "batch_test",
		Name:    "Batch",
		Channels: []common.ChannelDef{
			{ChannelID: 0, Label: "CH0", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	}))

	indices := []uint64{0, 1, 2, 3}
	values := []int16{11, 22, 33, 44}
	n, err := db.WriteSampleBatch("batch_test", 0, indices, values)
	require.NoError(t, err)
	assert.Equal(t, 4, n)

	require.NoError(t, db.FlushMemTable("batch_test"))

	samples, err := db.QueryChannel("batch_test", 0)
	require.NoError(t, err)
	require.Len(t, samples, 4)
	assert.Equal(t, int16(11), samples[0])
	assert.Equal(t, int16(44), samples[3])
}
