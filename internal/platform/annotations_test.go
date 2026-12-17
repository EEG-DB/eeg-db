package platform

import (
	"database/sql"
	"encoding/json"
	"sync"
	"testing"

	domain "github.com/EEG-DB/eegdb-storage"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func annotationFixture(t *testing.T) AnnotationStore {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, InitAnnotations(db))
	require.NoError(t, InitAnnotations(db))
	return AnnotationStore{DB: db, Database: "lab", StudyID: "s", Actor: "a", Channels: []domain.ChannelDef{{ChannelID: 0}}}
}

func sampleLabels(name string) []Label {
	start, end := int64(100), int64(120)
	return []Label{{Label: name, StartUS: &start, EndUS: &end}}
}

func TestAnnotationVersions(t *testing.T) {
	a := annotationFixture(t)
	ctx := t.Context()
	v, err := a.Create(ctx, "review", sampleLabels("old"))
	require.NoError(t, err)
	var labels []Label
	require.NoError(t, json.Unmarshal(v.Labels, &labels))
	require.NotEmpty(t, labels[0].ID)
	require.EqualValues(t, 1, v.Revision)
	id := v.SetID
	_, err = PublishedLabels(ctx, a.DB, "lab", "s", id, 1)
	require.ErrorIs(t, err, domain.ErrNotFound)
	b := a
	b.Actor = "b"
	_, err = b.Version(ctx, id, 0)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = b.Publish(ctx, id, 1)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = b.Revise(ctx, id, 1, []Label{})
	require.ErrorIs(t, err, domain.ErrNotFound)
	pub, err := a.Publish(ctx, id, 1)
	require.NoError(t, err)
	require.NotEmpty(t, pub.PublishedAt)
	_, err = a.Publish(ctx, id, 1)
	require.ErrorIs(t, err, domain.ErrConflict)
	labels[0].Label = "new"
	next, err := a.Revise(ctx, id, 1, labels)
	require.NoError(t, err)
	require.EqualValues(t, 2, next.Revision)
	require.Empty(t, next.PublishedAt)
	_, err = a.Revise(ctx, id, 1, labels)
	require.ErrorIs(t, err, domain.ErrConflict)
	found, err := b.Version(ctx, id, 0)
	require.NoError(t, err)
	require.Equal(t, pub, found)
	visible, err := b.History(ctx, "")
	require.NoError(t, err)
	require.Len(t, visible, 1)
	require.Empty(t, visible[0].Labels)
	_, err = a.Publish(ctx, id, 2)
	require.NoError(t, err)
	raw, err := PublishedLabels(ctx, a.DB, "lab", "s", id, 1)
	require.NoError(t, err)
	require.Equal(t, v.Labels, raw)
	for _, pair := range [][2]string{{"lab", "other"}, {"other", "s"}} {
		_, err := PublishedLabels(ctx, a.DB, pair[0], pair[1], id, 1)
		require.ErrorIs(t, err, domain.ErrNotFound)
	}
}

func TestAnnotationConcurrentRevisions(t *testing.T) {
	a := annotationFixture(t)
	ctx := t.Context()
	v, err := a.Create(ctx, "test", []Label{})
	require.NoError(t, err)
	var wg sync.WaitGroup
	results := make([]error, 2)
	for i := range results {
		wg.Go(func() { _, results[i] = a.Revise(ctx, v.SetID, 1, sampleLabels("tag")) })
	}
	wg.Wait()
	if results[0] != nil {
		results[0], results[1] = results[1], results[0]
	}
	require.NoError(t, results[0])
	require.ErrorIs(t, results[1], domain.ErrConflict)
	_, err = a.Publish(ctx, v.SetID, 1)
	require.ErrorIs(t, err, domain.ErrConflict)
}
