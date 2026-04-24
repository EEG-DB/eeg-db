package meta

import (
	"testing"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoreGetAllEmpty(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	require.NoError(t, err)

	all := store.GetAll()
	assert.Empty(t, all)
}

func TestStoreGetAllMultiple(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	require.NoError(t, err)

	store.Create(makeTestStudy("s1"))
	store.Create(makeTestStudy("s2"))
	store.Create(makeTestStudy("s3"))

	all := store.GetAll()
	assert.Len(t, all, 3)

	// Verify all studies are present
	ids := make(map[string]bool)
	for _, s := range all {
		ids[s.StudyID] = true
	}
	assert.True(t, ids["s1"])
	assert.True(t, ids["s2"])
	assert.True(t, ids["s3"])
}

func TestStoreGetAllReturnsCopies(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	require.NoError(t, err)

	store.Create(makeTestStudy("s1"))

	all := store.GetAll()
	assert.Len(t, all, 1)

	// Mutate the returned study
	all[0].Name = "mutated"

	// Original should be unchanged
	original, _ := store.Get("s1")
	assert.NotEqual(t, "mutated", original.Name)
}

func TestStoreGetAllWithSSTableRefs(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	require.NoError(t, err)

	store.Create(makeTestStudy("s1"))
	store.Create(makeTestStudy("s2"))

	store.AddSSTableRef("s1", common.SSTableRef{
		FilePath:  "/data/s1.eegs",
		NumBlocks: 5,
	})
	store.AddSSTableRef("s2", common.SSTableRef{
		FilePath:  "/data/s2.eegs",
		NumBlocks: 10,
	})

	all := store.GetAll()
	assert.Len(t, all, 2)

	for _, s := range all {
		if s.StudyID == "s1" {
			assert.Len(t, s.SSTableFiles, 1)
			assert.Equal(t, "/data/s1.eegs", s.SSTableFiles[0].FilePath)
		} else if s.StudyID == "s2" {
			assert.Len(t, s.SSTableFiles, 1)
			assert.Equal(t, "/data/s2.eegs", s.SSTableFiles[0].FilePath)
		}
	}
}

func TestStoreGetAllAfterDelete(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	require.NoError(t, err)

	store.Create(makeTestStudy("s1"))
	store.Create(makeTestStudy("s2"))
	store.Create(makeTestStudy("s3"))

	store.Delete("s2")

	all := store.GetAll()
	assert.Len(t, all, 2)

	ids := make(map[string]bool)
	for _, s := range all {
		ids[s.StudyID] = true
	}
	assert.True(t, ids["s1"])
	assert.False(t, ids["s2"])
	assert.True(t, ids["s3"])
}

func TestStoreGetAllPersistence(t *testing.T) {
	dir := t.TempDir()

	// Create studies
	store1, err := NewStore(dir)
	require.NoError(t, err)
	store1.Create(makeTestStudy("persist1"))
	store1.Create(makeTestStudy("persist2"))

	// Reopen and verify GetAll works
	store2, err := NewStore(dir)
	require.NoError(t, err)

	all := store2.GetAll()
	assert.Len(t, all, 2)
}
