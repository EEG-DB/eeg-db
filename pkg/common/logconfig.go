package common

import (
	"encoding/json"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	EnvPerfEnabled = "EEGDB_PERF_ENABLED"
	EnvPerfVerbose = "EEGDB_PERF_VERBOSE"
)

// LogSettings is the runtime-adjustable logging configuration.
type LogSettings struct {
	Level           slog.Level `json:"level"`
	PerfEnabled     bool       `json:"perf_enabled"`
	PerfVerbose     bool       `json:"perf_verbose"`
	SlowThresholdMS int64      `json:"slow_threshold_ms"`
}

// DefaultLogSettings returns production-friendly defaults.
func DefaultLogSettings() LogSettings {
	return LogSettings{
		Level:           slog.LevelInfo,
		PerfEnabled:     true,
		PerfVerbose:     false,
		SlowThresholdMS: 100,
	}
}

var (
	settingsMu    sync.RWMutex
	settings      = DefaultLogSettings()
	slowThreshold = 100 * time.Millisecond
)

func init() {
	settings = settingsFromEnv()
	applySettingsLocked(settings)
}

func settingsFromEnv() LogSettings {
	s := DefaultLogSettings()
	if v := os.Getenv(EnvLogLevel); v != "" {
		s.Level = ParseLevel(v)
	}
	if v := os.Getenv(EnvPerfEnabled); v != "" {
		s.PerfEnabled = parseBool(v, s.PerfEnabled)
	}
	if v := os.Getenv(EnvPerfVerbose); v != "" {
		s.PerfVerbose = parseBool(v, s.PerfVerbose)
	}
	if v := os.Getenv(EnvSlowMS); v != "" {
		if ms, err := strconv.ParseInt(v, 10, 64); err == nil && ms >= 0 {
			s.SlowThresholdMS = ms
		}
	}
	return s
}

func parseBool(v string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

// GetLogSettings returns a snapshot of the current configuration.
func GetLogSettings() LogSettings {
	settingsMu.RLock()
	defer settingsMu.RUnlock()
	return settings
}

// ApplyLogSettings updates runtime logging. Safe to call from HTTP handlers while serving.
func ApplyLogSettings(s LogSettings) {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	if s.SlowThresholdMS < 0 {
		s.SlowThresholdMS = 0
	}
	settings = s
	applySettingsLocked(s)
}

// ApplyLogSettingsJSON parses JSON and applies settings (same keys as LogSettings).
func ApplyLogSettingsJSON(data []byte) error {
	var s LogSettings
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	ApplyLogSettings(s)
	return nil
}

func applySettingsLocked(s LogSettings) {
	levelVar.Set(s.Level)
	slowThreshold = time.Duration(s.SlowThresholdMS) * time.Millisecond
}

// SetSlowThreshold sets the duration above which perf logs use Warn.
func SetSlowThreshold(d time.Duration) {
	settingsMu.Lock()
	slowThreshold = d
	settings.SlowThresholdMS = d.Milliseconds()
	settingsMu.Unlock()
}

// SlowThreshold returns the current slow-operation threshold.
func SlowThreshold() time.Duration {
	settingsMu.RLock()
	defer settingsMu.RUnlock()
	return slowThreshold
}

// Level returns the current minimum slog level.
func Level() slog.Level {
	settingsMu.RLock()
	defer settingsMu.RUnlock()
	return settings.Level
}

// SetLevel changes the minimum log level and keeps settings in sync.
func SetLevel(level slog.Level) {
	settingsMu.Lock()
	settings.Level = level
	levelVar.Set(level)
	settingsMu.Unlock()
}

// DebugEnabled reports whether debug-level messages are emitted.
func DebugEnabled() bool {
	return Level() <= slog.LevelDebug
}

// PerfEnabled reports whether performance timers should emit logs.
func PerfEnabled() bool {
	settingsMu.RLock()
	defer settingsMu.RUnlock()
	return settings.PerfEnabled
}

// PerfVerbose reports whether all completed operations are logged (not only slow ones).
func PerfVerbose() bool {
	settingsMu.RLock()
	defer settingsMu.RUnlock()
	return settings.PerfVerbose
}

// SetPerfEnabled toggles performance logging at runtime.
func SetPerfEnabled(enabled bool) {
	settingsMu.Lock()
	settings.PerfEnabled = enabled
	settingsMu.Unlock()
}

// SetPerfVerbose toggles verbose performance logging at runtime.
func SetPerfVerbose(verbose bool) {
	settingsMu.Lock()
	settings.PerfVerbose = verbose
	settingsMu.Unlock()
}
