package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eegdb/eegdb/pkg/db"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOpenCreatesDefaultDatabaseUnderDatabasesDir(t *testing.T) {
	root := t.TempDir()
	srv, err := Open(db.Options{DataDir: root})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })

	require.NotNil(t, srv.Database())
	_, err = os.Stat(filepath.Join(root, databasesDirName, defaultDatabaseName, "meta", "meta.db"))
	require.NoError(t, err)
	assert.Equal(t, []string{defaultDatabaseName}, srv.ListDatabases())
}

func TestOpenDatabaseCreatesIndependentDirectory(t *testing.T) {
	root := t.TempDir()
	srv, err := Open(db.Options{DataDir: root})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })

	other, err := srv.OpenDatabase("lab2")
	require.NoError(t, err)
	require.NotNil(t, other)

	_, err = os.Stat(filepath.Join(root, databasesDirName, "lab2", "meta", "meta.db"))
	require.NoError(t, err)
	assert.Equal(t, other, srv.DatabaseByName("lab2"))
	assert.ElementsMatch(t, []string{defaultDatabaseName, "lab2"}, srv.ListDatabases())
}
