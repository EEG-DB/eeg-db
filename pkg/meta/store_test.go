package meta

import (
	"testing"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func makeTestStudy(id string) *common.Study {
	return &common.Study{
		StudyID:   id,
		Name:      id,
		CreatedAt: time.Now().UTC(),
		Attributes: common.StudyAttrs{
			Lab:      "test_lab",
			Paradigm: "oddball",
		},
		Channels: []common.ChannelDef{
			{ChannelID: 0, Label: "EEG_F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	}
}

func newStoreForTest(t *testing.T, dir string) *Store {
	t.Helper()
	store, err := NewStore(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	return store
}

func TestStoreCreateAndGet(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	study := makeTestStudy("study_001")
	err := store.Create(study)
	require.NoError(t, err)

	got, err := store.Get("study_001")
	require.NoError(t, err)
	assert.Equal(t, "study_001", got.StudyID)
	assert.Equal(t, "test_lab", got.Attributes.Lab)
	assert.Len(t, got.Channels, 1)
}

func TestStoreCreateDuplicate(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	study := makeTestStudy("dup_study")
	store.Create(study)
	err := store.Create(study)
	assert.Error(t, err)
}

func TestStoreCreateEmptyID(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	err := store.Create(&common.Study{})
	assert.Error(t, err)
}

func TestStoreGetNotFound(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	_, err := store.Get("nonexistent")
	assert.Error(t, err)
}

func TestStoreUpdate(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	study := makeTestStudy("study_upd")
	store.Create(study)

	study.Attributes.Paradigm = "resting"
	err := store.Update(study)
	require.NoError(t, err)

	got, _ := store.Get("study_upd")
	assert.Equal(t, "resting", got.Attributes.Paradigm)
}

func TestStoreUpdateNotFound(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	err := store.Update(&common.Study{StudyID: "ghost"})
	assert.Error(t, err)
}

func TestStoreDelete(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	store.Create(makeTestStudy("study_del"))
	err := store.Delete("study_del")
	require.NoError(t, err)

	_, err = store.Get("study_del")
	assert.Error(t, err)
	assert.Equal(t, 0, store.Count())
}

func TestStoreList(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	store.Create(makeTestStudy("s1"))
	store.Create(makeTestStudy("s2"))
	store.Create(makeTestStudy("s3"))

	ids := store.List()
	assert.Len(t, ids, 3)
}

func TestStoreCount(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	assert.Equal(t, 0, store.Count())
	store.Create(makeTestStudy("s1"))
	assert.Equal(t, 1, store.Count())
	store.Create(makeTestStudy("s2"))
	assert.Equal(t, 2, store.Count())
}

func TestStoreAddSSTableRef(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	store.Create(makeTestStudy("study_sst"))

	ref := common.SSTableRef{
		FilePath:  "/data/test.edb",
		NumBlocks: 10,
	}
	err := store.AddSSTableRef("study_sst", ref)
	require.NoError(t, err)

	got, _ := store.Get("study_sst")
	assert.Len(t, got.SSTableFiles, 1)
	assert.Equal(t, "/data/test.edb", got.SSTableFiles[0].FilePath)
	assert.Equal(t, 10, got.SSTableFiles[0].NumBlocks)
}

func TestStorePersistence(t *testing.T) {
	dir := t.TempDir()

	// Create and populate
	store := newStoreForTest(t, dir)
	store.Create(makeTestStudy("persist_001"))
	store.Create(makeTestStudy("persist_002"))
	require.NoError(t, store.Close())

	// Reopen should load from disk.
	store2 := newStoreForTest(t, dir)
	assert.Equal(t, 2, store2.Count())

	got, err := store2.Get("persist_001")
	require.NoError(t, err)
	assert.Equal(t, "test_lab", got.Attributes.Lab)
}

func TestStoreGetReturnsCopy(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	store.Create(makeTestStudy("study_copy"))
	got, _ := store.Get("study_copy")

	got.Name = "mutated"

	original, _ := store.Get("study_copy")
	assert.NotEqual(t, "mutated", original.Name, "Get should return a copy")
}
