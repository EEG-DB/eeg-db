package common

import (
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
)

const (
	EnvLogLevel  = "EEGDB_LOG_LEVEL"
	EnvLogFormat = "EEGDB_LOG_FORMAT"
	EnvSlowMS    = "EEGDB_SLOW_MS"
)

// LogConfig configures the process-wide slog default logger (used at startup).
type LogConfig struct {
	Level     slog.Level
	Format    string // "text" (default) or "json"
	Output    io.Writer
	AddSource bool
}

var (
	levelVar     slog.LevelVar
	initOnce     sync.Once
	defaultLevel = slog.LevelInfo
)

// Init configures slog's default logger. Safe to call again (e.g. after parsing flags).
func Init(cfg LogConfig) {
	if cfg.Output == nil {
		cfg.Output = os.Stderr
	}
	if cfg.Level == 0 {
		cfg.Level = defaultLevel
	}

	opts := &slog.HandlerOptions{
		Level:     &levelVar,
		AddSource: cfg.AddSource,
	}

	var handler slog.Handler
	switch strings.ToLower(strings.TrimSpace(cfg.Format)) {
	case "json":
		handler = slog.NewJSONHandler(cfg.Output, opts)
	default:
		handler = slog.NewTextHandler(cfg.Output, opts)
	}

	slog.SetDefault(slog.New(handler))
	initOnce.Do(func() {})

	settingsMu.Lock()
	if cfg.Level != 0 {
		settings.Level = cfg.Level
		levelVar.Set(cfg.Level)
	}
	settingsMu.Unlock()
}

// InitFromEnv initializes logging from environment variables.
func InitFromEnv() {
	s := settingsFromEnv()
	Init(LogConfig{
		Level:  s.Level,
		Format: os.Getenv(EnvLogFormat),
	})
	ApplyLogSettings(s)
}

// ParseLevel parses debug|info|warn|error (default info).
func ParseLevel(s string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// LevelString returns the level name for API responses.
func LevelString(l slog.Level) string {
	switch l {
	case slog.LevelDebug:
		return "debug"
	case slog.LevelWarn:
		return "warn"
	case slog.LevelError:
		return "error"
	default:
		return "info"
	}
}

// ParseLevelString parses a level name for API requests.
func ParseLevelString(s string) (slog.Level, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug, true
	case "info":
		return slog.LevelInfo, true
	case "warn", "warning":
		return slog.LevelWarn, true
	case "error":
		return slog.LevelError, true
	default:
		return 0, false
	}
}

// L returns a logger with a fixed component field.
func L(component string) *slog.Logger {
	return slog.Default().With("component", component)
}
