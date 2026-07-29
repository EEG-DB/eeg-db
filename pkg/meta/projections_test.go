package meta

import (
	"context"
	"testing"
	"time"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoreProjectionQueries(t *testing.T) {
	store := openTestStore(t)
	old := makeTestStudy("old")
	old.CreatedAt = time.Now().UTC().Add(-48 * time.Hour)
	require.NoError(t, store.Create(context.Background(), old))
	require.NoError(t, store.Create(context.Background(), makeTestStudy("new")))
	require.NoError(t, store.AddSSTableRef(context.Background(), "old", domain.SSTableRef{
		FilePath: "old.edb", DataSize: 100, RemoteKey: "remote/old.edb",
	}))

	expired, err := store.ListStudiesBefore(context.Background(), time.Now().UTC().Add(-24*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, []string{"old"}, expired)

	recovery, err := store.ListRecoveryStudies(context.Background())
	require.NoError(t, err)
	require.Len(t, recovery, 2)
	assert.NotEmpty(t, recovery[0].Channels)
	assert.NotEmpty(t, recovery[1].Channels)

	stats, err := store.SSTableStats(context.Background())
	require.NoError(t, err)
	assert.Equal(t, StorageStats{Referenced: 1, RemoteOnly: 1, ActiveBytes: 100}, stats)
}
