package config

import (
	"os"
	"path/filepath"
	"strings"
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
	assert.Equal(t, uint32(10000), opts.ImportBlockDurationMs)
	assert.Equal(t, 1.0, opts.SegmentDurationSec)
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
	assert.Equal(t, 8081, cfg.Server.TCPPort)
	assert.Equal(t, int64(67108864), cfg.Storage.MemTableSize)
	assert.Equal(t, "1h", cfg.Storage.CompactionInterval)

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

func TestDefaultUsesLoggingEnv(t *testing.T) {
	t.Setenv("EEGDB_LOG_LEVEL", "debug")
	t.Setenv("EEGDB_LOG_FORMAT", "json")
	t.Setenv("EEGDB_PERF_ENABLED", "false")
	t.Setenv("EEGDB_SLOW_MS", "250")

	cfg := Default()
	assert.Equal(t, "debug", cfg.Logging.Level)
	assert.Equal(t, "json", cfg.Logging.Format)
	require.NotNil(t, cfg.Logging.PerfEnabled)
	assert.False(t, *cfg.Logging.PerfEnabled)
	assert.Equal(t, int64(250), cfg.Logging.SlowThresholdMS)
}

func TestLoadRejectsUnknownKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.yaml")
	require.NoError(t, os.WriteFile(path, []byte("storage:\n  flush_intervall: 5m\n"), 0644))

	_, err := Load(path)
	require.Error(t, err)
	assert.True(t, strings.Contains(err.Error(), "field flush_intervall not found"), err.Error())
}

func TestLoadRejectsInvalidDurationsAndPorts(t *testing.T) {
	for name, body := range map[string]string{
		"negative duration": "storage:\n  flush_interval: -5m\n",
		"zero http port":    "server:\n  http_port: 0\n",
		"bad log level":     "logging:\n  level: noisy\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "bad.yaml")
			require.NoError(t, os.WriteFile(path, []byte(body), 0644))
			_, err := Load(path)
			require.Error(t, err)
		})
	}
}
