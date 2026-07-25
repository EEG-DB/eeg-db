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
	assert.True(t, cfg.Server.HTTPEnabled)
	assert.False(t, cfg.Server.TCPEnabled)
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
	assert.True(t, cfg.Server.HTTPEnabled)
	assert.True(t, cfg.Server.TCPEnabled)
	assert.Equal(t, 8080, cfg.Server.HTTPPort)
	assert.Equal(t, 8081, cfg.Server.TCPPort)
	assert.Equal(t, int64(67108864), cfg.Storage.MemTableSize)
	assert.Equal(t, "1h", cfg.Storage.CompactionInterval)
	assert.Equal(t, 1000000, cfg.Query.MaxSamples)
	assert.Equal(t, 16, cfg.Query.MaxConcurrent)
	assert.Equal(t, "30s", cfg.Query.Timeout)

	http, err := cfg.HTTPServerSettings()
	require.NoError(t, err)
	assert.Equal(t, 30*time.Second, http.ReadTimeout)
	assert.Equal(t, 1000000, http.MaxQuerySamples)
	assert.Equal(t, 16, http.MaxQueryConcurrent)
	assert.Equal(t, 30*time.Second, http.QueryTimeout)
	assert.True(t, http.AccessLogEnabled)
	assert.True(t, http.MetricsEnabled)
	assert.False(t, http.PprofEnabled)

	opts, err := cfg.DBOptions()
	require.NoError(t, err)
	assert.True(t, opts.AuditEnabled)
	assert.True(t, opts.AuditConfigured)
	assert.Equal(t, int64(100), opts.AuditMaxSizeMB)
	assert.Equal(t, 10, opts.AuditMaxBackups)
}

func TestDBOptionsPreservesExplicitlyDisabledAudit(t *testing.T) {
	cfg := Default()
	cfg.Audit.Enabled = false
	cfg.Audit.MaxSizeMB = 0
	cfg.Audit.MaxBackups = 0

	opts, err := cfg.DBOptions()
	require.NoError(t, err)
	assert.False(t, opts.AuditEnabled)
	assert.True(t, opts.AuditConfigured)
}

func TestLoadRejectsInvalidAllowedIP(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.yaml")
	require.NoError(t, os.WriteFile(path, []byte("server:\n  allowed_ips:\n    - not-an-ip\n"), 0644))
	_, err := Load(path)
	require.Error(t, err)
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
		"negative duration":     "storage:\n  flush_interval: -5m\n",
		"zero http port":        "server:\n  http_port: 0\n",
		"bad log level":         "logging:\n  level: noisy\n",
		"bad query limit":       "query:\n  max_samples: -1\n",
		"bad query concurrency": "query:\n  max_concurrent: -1\n",
		"bad query timeout":     "query:\n  timeout: -1s\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "bad.yaml")
			require.NoError(t, os.WriteFile(path, []byte(body), 0644))
			_, err := Load(path)
			require.Error(t, err)
		})
	}
}
