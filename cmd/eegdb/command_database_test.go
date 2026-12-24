package main

import (
	"bytes"
	"path/filepath"
	"testing"

	db "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/EEG-DB/eeg-db/pkg/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunDatabaseCLI(t *testing.T) {
	databaseServer, err := server.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })

	var output bytes.Buffer
	require.NoError(t, runDatabaseCLI(databaseServer, databaseCreate, "lab", &output))
	assert.Equal(t, "Database created: lab\n", output.String())

	output.Reset()
	require.NoError(t, runDatabaseCLI(databaseServer, databaseList, "", &output))
	assert.Equal(t, "default\nlab\n", output.String())

	output.Reset()
	require.NoError(t, runDatabaseCLI(databaseServer, databaseDelete, "lab", &output))
	assert.Equal(t, "Database deleted: lab\n", output.String())
}

func TestDatabaseRestoreDir(t *testing.T) {
	root := t.TempDir()
	got, err := databaseRestoreDir(root, "lab-2")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(root, "databases", "lab-2"), got)

	_, err = databaseRestoreDir(root, "../escape")
	require.ErrorIs(t, err, server.ErrInvalidDatabaseName)
}
