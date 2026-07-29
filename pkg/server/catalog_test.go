package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCatalogRetireMovesDatabaseOutOfActiveCatalog(t *testing.T) {
	catalog, err := openCatalog(t.TempDir())
	require.NoError(t, err)
	path, err := catalog.CreateDir("lab")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(path, "marker"), []byte("data"), 0o600))

	retired, err := catalog.retire("lab")
	require.NoError(t, err)
	_, err = os.Stat(path)
	require.ErrorIs(t, err, os.ErrNotExist)
	data, err := os.ReadFile(filepath.Join(retired, "marker"))
	require.NoError(t, err)
	assert.Equal(t, []byte("data"), data)
	assert.Equal(t, catalog.trashDir(), filepath.Dir(retired))
}

func TestCatalogDeletePurgesRetiredDatabase(t *testing.T) {
	catalog, err := openCatalog(t.TempDir())
	require.NoError(t, err)
	_, err = catalog.CreateDir("lab")
	require.NoError(t, err)

	require.NoError(t, catalog.Delete("lab"))
	entries, err := os.ReadDir(catalog.trashDir())
	require.NoError(t, err)
	assert.Empty(t, entries)
}
