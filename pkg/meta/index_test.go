package meta

import (
	"context"
	"testing"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestIndex(t *testing.T) *Index {
	t.Helper()
	dir := t.TempDir()
	store, err := NewStore(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	return NewIndex(store.Database())
}

func mustFindStudies(t *testing.T, idx *Index, ctx context.Context, attrs map[string]string) []string {
	t.Helper()
	studies, err := idx.FindStudies(ctx, attrs)
	require.NoError(t, err)
	return studies
}

func mustFindStudiesByAttr(t *testing.T, idx *Index, ctx context.Context, key, value string) []string {
	t.Helper()
	studies, err := idx.FindStudiesByAttr(ctx, key, value)
	require.NoError(t, err)
	return studies
}

func mustIndexStats(t *testing.T, idx *Index, ctx context.Context) map[string]interface{} {
	t.Helper()
	stats, err := idx.Stats(ctx)
	require.NoError(t, err)
	return stats
}

func TestIndexSingleAttribute(t *testing.T) {
	idx := newTestIndex(t)

	idx.IndexStudy(context.Background(), &domain.Study{
		StudyID:    "s1",
		Attributes: domain.StudyAttrs{Lab: "PKU"},
	})

	idx.IndexStudy(context.Background(), &domain.Study{
		StudyID:    "s2",
		Attributes: domain.StudyAttrs{Lab: "PKU"},
	})

	idx.IndexStudy(context.Background(), &domain.Study{
		StudyID:    "s3",
		Attributes: domain.StudyAttrs{Lab: "THU"},
	})

	results := mustFindStudies(t, idx, context.Background(), map[string]string{"lab": "PKU"})
	assert.Equal(t, []string{"s1", "s2"}, results)

	results = mustFindStudies(t, idx, context.Background(), map[string]string{"lab": "THU"})
	assert.Equal(t, []string{"s3"}, results)

	results = mustFindStudies(t, idx, context.Background(), map[string]string{"lab": "MIT"})
	assert.Nil(t, results)
}

func TestIndexANDSemantics(t *testing.T) {
	idx := newTestIndex(t)

	idx.IndexStudy(context.Background(), &domain.Study{
		StudyID:    "s1",
		Attributes: domain.StudyAttrs{Lab: "PKU", Paradigm: "oddball"},
	})

	idx.IndexStudy(context.Background(), &domain.Study{
		StudyID:    "s2",
		Attributes: domain.StudyAttrs{Lab: "PKU", Paradigm: "resting"},
	})

	idx.IndexStudy(context.Background(), &domain.Study{
		StudyID:    "s3",
		Attributes: domain.StudyAttrs{Lab: "THU", Paradigm: "oddball"},
	})

	// lab=PKU AND paradigm=oddball => s1
	results := mustFindStudies(t, idx, context.Background(), map[string]string{"lab": "PKU", "paradigm": "oddball"})
	assert.Equal(t, []string{"s1"}, results)

	// lab=THU AND paradigm=resting => none
	results = mustFindStudies(t, idx, context.Background(), map[string]string{"lab": "THU", "paradigm": "resting"})
	assert.Nil(t, results)
}

func TestIndexFindStudiesEmpty(t *testing.T) {
	idx := newTestIndex(t)
	results := mustFindStudies(t, idx, context.Background(), map[string]string{})
	assert.Nil(t, results)
}

func TestIndexRemoveStudy(t *testing.T) {
	idx := newTestIndex(t)

	idx.IndexStudy(context.Background(), &domain.Study{StudyID: "s1", Attributes: domain.StudyAttrs{Lab: "PKU"}})
	idx.IndexStudy(context.Background(), &domain.Study{StudyID: "s2", Attributes: domain.StudyAttrs{Lab: "PKU"}})

	results := mustFindStudies(t, idx, context.Background(), map[string]string{"lab": "PKU"})
	assert.Equal(t, []string{"s1", "s2"}, results)

	idx.RemoveStudy(context.Background(), "s1")
	results = mustFindStudies(t, idx, context.Background(), map[string]string{"lab": "PKU"})
	assert.Equal(t, []string{"s2"}, results)
}

func TestIndexUpdateStudy(t *testing.T) {
	idx := newTestIndex(t)

	idx.IndexStudy(context.Background(), &domain.Study{StudyID: "s1", Attributes: domain.StudyAttrs{Lab: "PKU"}})
	results := mustFindStudies(t, idx, context.Background(), map[string]string{"lab": "PKU"})
	assert.Equal(t, []string{"s1"}, results)

	// Update: change lab
	idx.IndexStudy(context.Background(), &domain.Study{StudyID: "s1", Attributes: domain.StudyAttrs{Lab: "THU"}})

	results = mustFindStudies(t, idx, context.Background(), map[string]string{"lab": "PKU"})
	assert.Nil(t, results)

	results = mustFindStudies(t, idx, context.Background(), map[string]string{"lab": "THU"})
	assert.Equal(t, []string{"s1"}, results)
}

func TestIndexFindStudiesByAttr(t *testing.T) {
	idx := newTestIndex(t)

	idx.IndexStudy(context.Background(), &domain.Study{StudyID: "s1", Attributes: domain.StudyAttrs{Paradigm: "oddball"}})

	results := mustFindStudiesByAttr(t, idx, context.Background(), "paradigm", "oddball")
	assert.Equal(t, []string{"s1"}, results)
}

func TestIndexGetStudyAttrs(t *testing.T) {
	idx := newTestIndex(t)

	idx.IndexStudy(context.Background(), &domain.Study{
		StudyID:    "s1",
		Attributes: domain.StudyAttrs{Lab: "PKU", Paradigm: "oddball"},
	})

	attrs, ok := idx.GetStudyAttrs(context.Background(), "s1")
	assert.True(t, ok)
	assert.Equal(t, "PKU", attrs["lab"])
	assert.Equal(t, "oddball", attrs["paradigm"])

	_, ok = idx.GetStudyAttrs(context.Background(), "nonexistent")
	assert.False(t, ok)
}

func TestIndexRebuild(t *testing.T) {
	idx := newTestIndex(t)

	idx.IndexStudy(context.Background(), &domain.Study{StudyID: "s1", Attributes: domain.StudyAttrs{Lab: "PKU"}})
	idx.IndexStudy(context.Background(), &domain.Study{StudyID: "s2", Attributes: domain.StudyAttrs{Lab: "THU"}})

	// Rebuild with different data
	studies := []*domain.Study{
		{StudyID: "x1", Attributes: domain.StudyAttrs{Lab: "MIT"}},
		{StudyID: "x2", Attributes: domain.StudyAttrs{Lab: "MIT"}},
	}
	idx.Rebuild(context.Background(), studies)

	results := mustFindStudies(t, idx, context.Background(), map[string]string{"lab": "MIT"})
	assert.Equal(t, []string{"x1", "x2"}, results)

	results = mustFindStudies(t, idx, context.Background(), map[string]string{"lab": "PKU"})
	assert.Nil(t, results)
}

func TestIndexStats(t *testing.T) {
	idx := newTestIndex(t)

	idx.IndexStudy(context.Background(), &domain.Study{StudyID: "s1", Attributes: domain.StudyAttrs{Lab: "PKU", Paradigm: "oddball"}})
	idx.IndexStudy(context.Background(), &domain.Study{StudyID: "s2", Attributes: domain.StudyAttrs{Lab: "PKU", Condition: "baseline"}})

	stats := mustIndexStats(t, idx, context.Background())
	assert.Equal(t, 2, stats["num_studies"])
	// postings: lab=PKU, paradigm=oddball, condition=baseline
	assert.Equal(t, 3, stats["num_postings"])
}

func TestIndexCustomAttributes(t *testing.T) {
	idx := newTestIndex(t)

	idx.IndexStudy(context.Background(), &domain.Study{
		StudyID: "s1",
		Attributes: domain.StudyAttrs{
			Custom: map[string]string{"project": "alpha"},
		},
	})

	results := mustFindStudies(t, idx, context.Background(), map[string]string{"project": "alpha"})
	assert.Equal(t, []string{"s1"}, results)
}

func TestValidateAttrKey(t *testing.T) {
	assert.NoError(t, ValidateAttrKey("lab"))
	assert.Error(t, ValidateAttrKey(""))
	assert.Error(t, ValidateAttrKey("key=value"))
}
