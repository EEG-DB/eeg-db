package platform

import (
	"testing"

	domain "github.com/EEG-DB/eegdb-storage"
	"github.com/stretchr/testify/require"
)

func TestReviewAtomicPublication(t *testing.T) {
	reviewer := annotationFixture(t)
	ctx := t.Context()
	task, err := reviewer.CreateTask(ctx, "task", []string{"b", "c"})
	require.NoError(t, err)
	user := reviewer
	user.Actor = "b"
	user.Database = "other"
	_, err = user.Task(ctx, task.ID)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = user.SubmitLabels(ctx, task.ID, []Label{})
	require.ErrorIs(t, err, domain.ErrConflict)
	user.Database = reviewer.Database
	user.StudyID = "other"
	_, err = user.SubmitLabels(ctx, task.ID, []Label{})
	require.ErrorIs(t, err, domain.ErrConflict)
	user.StudyID = reviewer.StudyID
	for _, name := range []string{"b", "c"} {
		user.Actor = name
		_, err = user.SubmitLabels(ctx, task.ID, sampleLabels(name))
		require.NoError(t, err)
	}
	decided, err := reviewer.ReviewLabels(ctx, task.ID, "agreed", sampleLabels("final"))
	require.NoError(t, err)
	db := reviewer.DB
	_, err = db.Exec(`CREATE TRIGGER fail_insert BEFORE INSERT ON annotation_publications BEGIN SELECT RAISE(ABORT,'failure'); END`)
	require.NoError(t, err)
	_, err = reviewer.PublishConsensus(ctx, task.ID)
	require.ErrorContains(t, err, "failure")
	check, err := reviewer.Task(ctx, task.ID)
	require.NoError(t, err)
	require.Equal(t, "reviewed", check.Status)
	require.Empty(t, check.SetID)
	history, err := reviewer.Storage.AnnotationHistory(ctx, reviewer.StudyID, "")
	require.NoError(t, err)
	require.Empty(t, history, "failed consensus must not leave storage labels")
	_, err = db.Exec(`DROP TRIGGER fail_insert`)
	require.NoError(t, err)
	v, err := reviewer.PublishConsensus(ctx, task.ID)
	require.NoError(t, err)
	labels, err := PublishedLabels(ctx, db, reviewer.Storage, reviewer.Database, reviewer.StudyID, v.SetID, 1)
	require.NoError(t, err)
	require.Equal(t, decided.Consensus, labels)
	_, err = reviewer.Revise(ctx, v.SetID, 1, []Label{})
	require.ErrorIs(t, err, domain.ErrConflict)
}
