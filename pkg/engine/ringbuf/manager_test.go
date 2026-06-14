package ringbuf

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestManagerAlignsMultiChannelWindow(t *testing.T) {
	const window = 4
	var writes [][4]interface{} // study, ch, start, len
	writeFn := func(studyID string, channelID uint16, startIndex uint64, values []int16) error {
		writes = append(writes, [4]interface{}{studyID, channelID, startIndex, len(values)})
		return nil
	}
	m := NewManager(window, writeFn)
	m.RegisterStudy("s1", []uint16{0, 1})

	// Channel 1 arrives first — should not flush until channel 0 catches up.
	require.NoError(t, m.WriteInt16("s1", 1, 0, []int16{10, 11, 12, 13}))
	assert.Empty(t, writes)

	require.NoError(t, m.WriteInt16("s1", 0, 0, []int16{0, 1, 2, 3}))
	require.Len(t, writes, 2)
	assert.Equal(t, uint16(0), writes[0][1])
	assert.Equal(t, uint64(0), writes[0][2])
	assert.Equal(t, 4, writes[0][3])
	assert.Equal(t, uint16(1), writes[1][1])
}

func TestManagerOutOfOrderWithinWindow(t *testing.T) {
	const window = 4
	var flushed int
	writeFn := func(studyID string, channelID uint16, startIndex uint64, values []int16) error {
		flushed += len(values)
		return nil
	}
	m := NewManager(window, writeFn)
	m.RegisterStudy("s1", []uint16{0})

	require.NoError(t, m.WriteInt16("s1", 0, 2, []int16{2, 3}))
	require.NoError(t, m.WriteInt16("s1", 0, 0, []int16{0, 1}))
	require.NoError(t, m.Flush("s1"))
	assert.Equal(t, 4, flushed)
}
