package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultMatchesDBDefaults(t *testing.T) {
	cfg := Default()
	assert.False(t, cfg.Server.HTTPEnabled)
	assert.True(t, cfg.Server.TCPEnabled)
	assert.True(t, cfg.Auth.Enabled)
	assert.Equal(t, "0s", cfg.Auth.SessionIdleTimeout)
	assert.Equal(t, "./data", cfg.Storage.DataDir)
	assert.Equal(t, int64(64*1024*1024), cfg.Storage.MemTableSize)
	assert.Equal(t, 2, cfg.Storage.MemTableCount)
	assert.Equal(t, 60.0, cfg.Storage.MaxBlockDurationSec)
	assert.Equal(t, "5m", cfg.Storage.FlushInterval)
}

func TestLoadExampleYAML(t *testing.T) {
	path := filepath.Join("..", "..", "config.example.yaml")
	if _, err := os.Stat(path); err != nil {
		t.Skip("config.example.yaml not in repo root from test cwd")
	}
	cfg, err := Load(path)
	require.NoError(t, err)
	assert.False(t, cfg.Server.HTTPEnabled)
	assert.True(t, cfg.Server.TCPEnabled)
	assert.Equal(t, 8080, cfg.Server.HTTPPort)
	assert.Equal(t, 8081, cfg.Server.TCPPort)
	assert.Equal(t, int64(67108864), cfg.Storage.MemTableSize)
	assert.Equal(t, 60.0, cfg.Storage.MaxBlockDurationSec)
	assert.Equal(t, 2, cfg.Storage.MemTableCount)
	assert.Equal(t, "1h", cfg.Storage.CompactionInterval)
	assert.Equal(t, domain.DefaultCompactionTargetFileSize, cfg.Storage.CompactionTargetFileSize)
	assert.Equal(t, 1000000, cfg.Query.MaxSamples)
	assert.Equal(t, 16, cfg.Query.MaxConcurrent)
	assert.Equal(t, "30s", cfg.Query.Timeout)

	http, err := cfg.HTTPServerSettings()
	require.NoError(t, err)
	assert.Equal(t, 30*time.Second, http.ReadTimeout)
	tcp, err := cfg.TCPServerSettings()
	require.NoError(t, err)
	assert.Equal(t, cfg.Server.TCPPort, tcp.Port)
	assert.Equal(t, 30*time.Second, tcp.ReadTimeout)
	assert.Equal(t, 30*time.Second, tcp.WriteTimeout)
	assert.Equal(t, 1000000, http.MaxQuerySamples)
	assert.Equal(t, 16, http.MaxQueryConcurrent)
	assert.Equal(t, 30*time.Second, http.QueryTimeout)
	assert.True(t, http.AccessLogEnabled)
	assert.True(t, http.MetricsEnabled)
	assert.False(t, http.PprofEnabled)

	assert.True(t, cfg.Audit.Enabled)
	assert.True(t, cfg.Auth.Enabled)
	assert.Equal(t, int64(100), cfg.Audit.MaxSizeMB)
	assert.Equal(t, 10, cfg.Audit.MaxBackups)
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
		"bad read limit":        "query:\n  max_read_samples: -1\n",
		"bad query concurrency": "query:\n  max_concurrent: -1\n",
		"bad query timeout":     "query:\n  timeout: -1s\n",
		"one memtable":          "storage:\n  memtable_count: 1\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "bad.yaml")
			require.NoError(t, os.WriteFile(path, []byte(body), 0644))
			_, err := Load(path)
			require.Error(t, err)
		})
	}
}

func TestSessionIdleTimeoutConfiguration(t *testing.T) {
	for _, tc := range []struct{ settings, expected string }{
		{"", "0s"},
		{"  session_idle_timeout: -1s", "-1s"},
		{"  session_idle_timeout: bad", ""},
		{"  session_idle_timeout: 90s", "90s"},
		{"  access_token_ttl: 10m", "10m"},
		{"  session_idle_timeout: 2m\n  access_token_ttl: 10m", ""},
		{"  session_idle_timeout: 25h", "25h"},
		{"  session_idle_timeout: 0s", "0s"},
	} {
		t.Run(tc.settings, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			require.NoError(t, os.WriteFile(path, []byte("auth:\n  enabled: false\n"+tc.settings+"\n"), 0600))
			cfg, err := Load(path)
			if tc.expected == "" {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.expected, cfg.Auth.SessionIdleTimeout)
		})
	}
}

func TestAdaptiveDurationSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "storage.yaml")
	load := func(settings string) (Config, error) {
		require.NoError(t, os.WriteFile(path, []byte("storage:\n  "+settings+"\n"), 0600))
		return Load(path)
	}
	cfg, err := load("max_block_duration_sec: 1.125")
	require.NoError(t, err)
	require.Equal(t, 1.125, cfg.Storage.MaxBlockDurationSec)
	for _, setting := range []string{
		"max_block_duration_sec: 0",
		"max_block_duration_sec: 0.0009",
		"max_block_duration_sec: 4294967.296",
		"max_block_duration_sec: .nan",
		"max_segment_duration_sec: 4",
		"max_block_duration_ms: 1000",
		"segment_duration_sec: 1",
		"flush_auto_window_duration: true",
	} {
		_, err = load(setting)
		require.Error(t, err, setting)
	}
}
