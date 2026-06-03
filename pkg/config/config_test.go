package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultMatchesDBDefaults(t *testing.T) {
	cfg := Default()
	opts, err := cfg.DBOptions()
	require.NoError(t, err)
	assert.Equal(t, "./data", opts.DataDir)
	assert.Equal(t, int64(64*1024*1024), opts.MemTableSize)
	assert.Equal(t, uint32(1000), opts.BlockDurationMs)
	assert.Equal(t, 5*time.Minute, opts.FlushInterval)
	assert.Equal(t, time.Hour, opts.GCInterval)
	assert.Equal(t, 24*time.Hour, opts.GCGracePeriod)
}

func TestLoadExampleYAML(t *testing.T) {
	path := filepath.Join("..", "..", "config.example.yaml")
	if _, err := os.Stat(path); err != nil {
		t.Skip("config.example.yaml not in repo root from test cwd")
	}
	cfg, err := Load(path)
	require.NoError(t, err)
	assert.Equal(t, 8080, cfg.Server.HTTPPort)
	assert.Equal(t, int64(67108864), cfg.Storage.MemTableSize)

	http, err := cfg.HTTPServerSettings(0)
	require.NoError(t, err)
	assert.Equal(t, 30*time.Second, http.ReadTimeout)
}

func TestApplyOverrides(t *testing.T) {
	cfg := Default()
	err := cfg.ApplyOverrides(Overrides{
		DataDir:       "/var/eegdb",
		HTTPPort:      9000,
		FlushInterval: 1 * time.Minute,
	})
	require.NoError(t, err)
	assert.Equal(t, "/var/eegdb", cfg.Storage.DataDir)
	assert.Equal(t, 9000, cfg.Server.HTTPPort)
	assert.Equal(t, "1m0s", cfg.Storage.FlushInterval)
}
