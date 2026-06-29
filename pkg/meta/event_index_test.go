package meta

import (
	"path/filepath"
	"testing"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	store, err := NewStore(filepath.Join(dir, "meta"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	return store
}

func TestEventIndexQueryFilter(t *testing.T) {
	store := openTestStore(t)
	idx := NewEventIndex(store.DB())

	events := []common.Event{
		{Onset: 100, Code: "stim_A", ChannelID: 0xFFFF},
		{Onset: 200, Code: "stim_B", ChannelID: 1},
		{Onset: 300, Code: "resp", ChannelID: 0xFFFF},
	}
	require.NoError(t, idx.ReplaceStudyEvents("s1", events))

	ch := uint16(1)
	got, err := idx.Query("s1", common.QueryEventsFilter{
		StartUS:    150,
		EndUS:      250,
		CodePrefix: "stim",
		ChannelID:  &ch,
	})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "stim_B", got[0].Code)
}

func TestEventIndexDeleteStudy(t *testing.T) {
	store := openTestStore(t)
	idx := NewEventIndex(store.DB())
	require.NoError(t, idx.ReplaceStudyEvents("s1", []common.Event{{Onset: 1, Code: "x"}}))
	require.NoError(t, idx.DeleteStudy("s1"))
	got, err := idx.Query("s1", common.QueryEventsFilter{})
	require.NoError(t, err)
	assert.Empty(t, got)
}
