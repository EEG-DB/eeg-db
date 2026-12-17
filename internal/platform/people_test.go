package platform

import (
	storage "github.com/EEG-DB/eegdb-storage"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestRegistryLinksReviewUndoAndScope(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db, err := Open(dir)
	require.NoError(t, err)
	defer func() { db.Close() }()
	link := func(scope, study, issuer, value string) PersonLink {
		result, err := LinkStudy(ctx, db, scope, study, "admin", Identifier{issuer, value, "match only"})
		require.NoError(t, err)
		return result
	}
	a := link("db1", "s1", "one", "123")
	require.Equal(t, "linked", a.State)
	require.Equal(t, a.PersonID, link("db1", "s2", "one", "123").PersonID)
	b := link("db2", "s1", "two", "123")
	require.NotEqual(t, a.PersonID, b.PersonID)
	require.Equal(t, []string{a.PersonID}, b.Candidates)
	_, err = LinkStudy(ctx, db, "db2", "s1", "admin", Identifier{"one", "123", ""})
	require.ErrorIs(t, err, storage.ErrConflict)
	res := Resolution{a.PersonID, b.PersonID, "manual review"}
	_, err = ResolvePeople(ctx, db, "admin", res, false)
	require.NoError(t, err)
	out, err := LookupPerson(ctx, db, "db1", "s1")
	require.NoError(t, err)
	require.Empty(t, out.Candidates)
	edge, err := ResolvePeople(ctx, db, "admin", res, true)
	require.NoError(t, err)
	require.Equal(t, a.PersonID, link("db1", "s3", "two", "123").PersonID)
	ids, err := PersonStudies(ctx, db, "db1", b.PersonID)
	require.NoError(t, err)
	require.Equal(t, []string{"s1", "s2", "s3"}, ids)
	_, err = ResolvePeople(ctx, db, "admin", res, true)
	require.ErrorIs(t, err, storage.ErrConflict)
	require.NoError(t, db.Close())
	db, err = Open(dir)
	require.NoError(t, err)
	require.NoError(t, UndoMerge(ctx, db, edge, "second"))
	require.ErrorIs(t, UndoMerge(ctx, db, edge, "admin"), storage.ErrConflict)
	require.Equal(t, b.PersonID, link("db1", "s3", "two", "123").PersonID)
	history, err := PersonHistory(ctx, db, a.PersonID)
	require.NoError(t, err)
	require.Len(t, history, 1)
	require.Equal(t, "second", history[0].UndoneBy)
	x, err := DatabaseKey("db", dir)
	require.NoError(t, err)
	y, err := DatabaseKey("db", t.TempDir())
	require.NoError(t, err)
	require.NotEqual(t, x, y)
}
