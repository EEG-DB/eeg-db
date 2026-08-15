package storage

import (
	"path/filepath"
	"testing"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/sstable"
	"github.com/stretchr/testify/require"
)

func TestSSTableFileStoreLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lifecycle.edb")
	files := SSTableFileStore{}

	state, err := files.State(path)
	require.NoError(t, err)
	require.Equal(t, SSTableFileMissing, state)

	writer, err := sstable.NewWriter(path, 1000)
	require.NoError(t, err)
	require.NoError(t, writer.WriteChannelDirectory([]domain.ChannelDef{{
		ChannelID:  0,
		Label:      "EEG",
		DataType:   domain.DataTypeADC_RAW_INT16,
		SampleRate: 256,
	}}))
	require.NoError(t, writer.Close())

	state, err = files.State(path)
	require.NoError(t, err)
	require.Equal(t, SSTableFileActive, state)
	exists, err := files.Exists(path)
	require.NoError(t, err)
	require.True(t, exists)
	size, err := files.Size(path)
	require.NoError(t, err)
	require.Positive(t, size)

	reader, err := files.Open(path)
	require.NoError(t, err)
	require.NoError(t, reader.Close())

	require.NoError(t, files.Retire(path))
	state, err = files.State(path)
	require.NoError(t, err)
	require.Equal(t, SSTableFileTombstoned, state)

	require.NoError(t, files.Remove(path))
	require.NoError(t, files.Remove(path))
	exists, err = files.Exists(path)
	require.NoError(t, err)
	require.False(t, exists)
	state, err = files.State(path)
	require.NoError(t, err)
	require.Equal(t, SSTableFileMissing, state)
}
