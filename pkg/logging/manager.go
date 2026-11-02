package logging

import (
	"fmt"
	"io"
	"log/slog"
	"path/filepath"

	corelogging "github.com/eegdb/eegdb-storage/pkg/logging"
	"github.com/eegdb/eegdb-storage/pkg/audit"
)

// Config describes every log file owned by the process.
type Config struct {
	Format string

	AccessEnabled bool
	AccessPath    string

	AuditEnabled    bool
	AuditPath       string
	AuditMaxSizeMB  int64
	AuditMaxBackups int
}

// Manager owns log outputs and their lifecycle.
type Manager struct {
	accessBase *slog.Logger
	audit      *audit.Logger
	outputs    []io.Closer
}

// NewManager creates all configured log files. Call Close during shutdown.
func NewManager(cfg Config) (*Manager, error) {
	if cfg.AccessEnabled && cfg.AccessPath != "" &&
		cfg.AuditEnabled && cfg.AuditPath != "" &&
		filepath.Clean(cfg.AccessPath) == filepath.Clean(cfg.AuditPath) {
		return nil, fmt.Errorf("access and audit logs cannot use the same file: %s", cfg.AccessPath)
	}

	manager := &Manager{
		accessBase: NewLogger(LogConfig{
			Level:  Level(),
			Format: cfg.Format,
			Output: io.Discard,
		}),
	}

	if cfg.AccessEnabled {
		manager.accessBase = slog.Default()
		if cfg.AccessPath != "" {
			output, err := corelogging.OpenFileWriter(cfg.AccessPath, 0, 0)
			if err != nil {
				return nil, fmt.Errorf("initialize access log: %w", err)
			}
			manager.outputs = append(manager.outputs, output)
			manager.accessBase = NewLogger(LogConfig{
				Level:  Level(),
				Format: cfg.Format,
				Output: output,
			})
		}
	}

	if cfg.AuditEnabled {
		output, err := corelogging.OpenFileWriter(cfg.AuditPath, cfg.AuditMaxSizeMB, cfg.AuditMaxBackups)
		if err != nil {
			_ = manager.Close()
			return nil, fmt.Errorf("initialize audit log: %w", err)
		}
		manager.outputs = append(manager.outputs, output)
		manager.audit = audit.NewLoggerWithLogID(output, ProcessLogID())
		manager.audit.SetErrorHandler(func(err error) {
			slog.Default().Error("audit log write failed", "err", err)
		})
	}
	return manager, nil
}

// AccessLogger returns the shared access output with a protocol component.
func (m *Manager) AccessLogger(component string) *slog.Logger {
	if m == nil {
		return NewLogger(LogConfig{Output: io.Discard}).With("component", component)
	}
	return m.accessBase.With("component", component)
}

// AuditLogger returns the process audit sink, or nil when auditing is disabled.
func (m *Manager) AuditLogger() *audit.Logger {
	if m == nil {
		return nil
	}
	return m.audit
}

// Close flushes and closes all log files owned by the manager.
func (m *Manager) Close() error {
	if m == nil {
		return nil
	}
	var firstErr error
	for index := len(m.outputs) - 1; index >= 0; index-- {
		if err := m.outputs[index].Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	m.outputs = nil
	return firstErr
}
