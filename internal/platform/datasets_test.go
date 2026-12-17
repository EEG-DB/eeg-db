package platform

import (
	storage "github.com/EEG-DB/eegdb-storage"
	"github.com/EEG-DB/eeg-db/internal/application"
	"github.com/stretchr/testify/require"
	"slices"
	"testing"
)

func TestFreezeChecksPreviousCopy(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db, err := Open(dir)
	require.NoError(t, err)
	defer db.Close()
	a, err := OpenArchive(db, dir)
	require.NoError(t, err)
	defer a.Close()
	live, err := storage.OpenDatabase(storage.DatabaseOptions{DataDir: t.TempDir()})
	require.NoError(t, err)
	defer live.Close()
	require.NoError(t, live.CreateStudy(ctx, &storage.Study{StudyID: "s", Channels: []storage.ChannelDef{{SampleRate: 256}}}))
	require.NoError(t, live.WriteSample(ctx, "s", 0, 0, 55))
	require.NoError(t, live.WriteSample(ctx, "s", 0, 2, 12))
	_, err = LinkStudy(ctx, db, "scope", "s", "admin", Identifier{"lab", "p", ""})
	require.NoError(t, err)
	req := DatasetRequest{Name: "set", Version: "1", Members: []Selection{{StudyID: "s"}}}
	src := application.TCPServices{StudyService: live, SignalReadService: live}
	_, err = a.Freeze(ctx, "scope", "writer", src, req, 1)
	require.ErrorIs(t, err, storage.ErrLimitExceeded)
	_, err = a.Freeze(ctx, "scope", "writer", src, req, 0)
	require.NoError(t, err)
	var id string
	require.NoError(t, db.QueryRow("SELECT archive_id FROM archived_signals").Scan(&id))
	require.NoError(t, a.signals.DeleteStudy(ctx, id))
	req.Version = "2"
	_, err = a.Freeze(ctx, "scope", "writer", src, req, 0)
	require.ErrorIs(t, err, storage.ErrConflict)
	versions, err := a.List(ctx, "scope")
	require.NoError(t, err)
	require.Len(t, versions, 1)
}
func TestPartitionUsesPeopleNotRows(t *testing.T) {
	persons := []string{"p", "p", "a", "b", "c", "d", "e", "f", "g", "h", "i"}
	weights := []int{80, 10, 10}
	plan := splitPeople(persons, 10, weights)
	counts := map[string]int{}
	for _, p := range plan {
		counts[p]++
	}
	require.Equal(t, map[string]int{"train": 8, "validation": 1, "test": 1}, counts)
	slices.Reverse(persons)
	require.Equal(t, plan, splitPeople(persons, 10, weights))
}
