package bootstrap

import (
	"log/slog"
	"testing"

	"github.com/eegdb/eegdb/pkg/config"
	"github.com/eegdb/eegdb/pkg/logging"
	"github.com/stretchr/testify/assert"
)

func TestApplyLoggingMapsRuntimeSettings(t *testing.T) {
	original := logging.GetLogSettings()
	t.Cleanup(func() {
		logging.ApplyLogSettings(original)
	})

	cfg := config.Default()
	enabled, verbose := false, true
	cfg.Logging.Level = "debug"
	cfg.Logging.PerfEnabled = &enabled
	cfg.Logging.PerfVerbose = &verbose
	cfg.Logging.SlowThresholdMS = 250

	ApplyLogging(cfg)

	settings := logging.GetLogSettings()
	assert.Equal(t, slog.LevelDebug, settings.Level)
	assert.False(t, settings.PerfEnabled)
	assert.True(t, settings.PerfVerbose)
	assert.Equal(t, int64(250), settings.SlowThresholdMS)
}
