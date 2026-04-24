package common

import (
	"fmt"
	"io"
	"log"
	"os"
	"sync"
)

// LogLevel represents the severity of a log message
type LogLevel int

const (
	LevelDebug LogLevel = iota
	LevelInfo
	LevelWarn
	LevelError
	LevelFatal
)

func (l LogLevel) String() string {
	switch l {
	case LevelDebug:
		return "DEBUG"
	case LevelInfo:
		return "INFO"
	case LevelWarn:
		return "WARN"
	case LevelError:
		return "ERROR"
	case LevelFatal:
		return "FATAL"
	default:
		return "UNKNOWN"
	}
}

// Logger is a structured logger for EEGDB
type Logger struct {
	mu     sync.RWMutex
	level  LogLevel
	output io.Writer
	prefix string
}

var (
	defaultLogger *Logger
	initOnce      sync.Once
)

// DefaultLogger returns the global default logger
func DefaultLogger() *Logger {
	initOnce.Do(func() {
		defaultLogger = NewLogger(LevelInfo, os.Stderr, "")
	})
	return defaultLogger
}

// SetDefaultLogger sets the global default logger
func SetDefaultLogger(l *Logger) {
	initOnce.Do(func() {}) // ensure init has run
	defaultLogger = l
}

// NewLogger creates a new logger
func NewLogger(level LogLevel, output io.Writer, prefix string) *Logger {
	return &Logger{
		level:  level,
		output: output,
		prefix: prefix,
	}
}

// NewDefaultLogger creates a logger with default settings
func NewDefaultLogger(prefix string) *Logger {
	return NewLogger(LevelInfo, os.Stderr, prefix)
}

// SetLevel sets the minimum log level
func (l *Logger) SetLevel(level LogLevel) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.level = level
}

// SetOutput sets the output writer
func (l *Logger) SetOutput(w io.Writer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.output = w
}

func (l *Logger) log(level LogLevel, msg string) {
	l.mu.RLock()
	minLevel := l.level
	out := l.output
	prefix := l.prefix
	l.mu.RUnlock()

	if level < minLevel {
		return
	}

	if prefix != "" {
		log.New(out, fmt.Sprintf("[%s] %s ", level.String(), prefix), log.LstdFlags|log.Lmicroseconds).Println(msg)
	} else {
		log.New(out, fmt.Sprintf("[%s] ", level.String()), log.LstdFlags|log.Lmicroseconds).Println(msg)
	}
}

func (l *Logger) logf(level LogLevel, format string, args ...interface{}) {
	l.log(level, fmt.Sprintf(format, args...))
}

// Debug logs a debug message
func (l *Logger) Debug(msg string) {
	l.log(LevelDebug, msg)
}

// Debugf logs a formatted debug message
func (l *Logger) Debugf(format string, args ...interface{}) {
	l.logf(LevelDebug, format, args...)
}

// Info logs an info message
func (l *Logger) Info(msg string) {
	l.log(LevelInfo, msg)
}

// Infof logs a formatted info message
func (l *Logger) Infof(format string, args ...interface{}) {
	l.logf(LevelInfo, format, args...)
}

// Warn logs a warning message
func (l *Logger) Warn(msg string) {
	l.log(LevelWarn, msg)
}

// Warnf logs a formatted warning message
func (l *Logger) Warnf(format string, args ...interface{}) {
	l.logf(LevelWarn, format, args...)
}

// Error logs an error message
func (l *Logger) Error(msg string) {
	l.log(LevelError, msg)
}

// Errorf logs a formatted error message
func (l *Logger) Errorf(format string, args ...interface{}) {
	l.logf(LevelError, format, args...)
}

// Fatal logs a fatal message and exits
func (l *Logger) Fatal(msg string) {
	l.log(LevelFatal, msg)
	os.Exit(1)
}

// Fatalf logs a formatted fatal message and exits
func (l *Logger) Fatalf(format string, args ...interface{}) {
	l.logf(LevelFatal, format, args...)
	os.Exit(1)
}

// WithPrefix returns a new logger with an additional prefix
func (l *Logger) WithPrefix(prefix string) *Logger {
	l.mu.RLock()
	defer l.mu.RUnlock()
	newPrefix := prefix
	if l.prefix != "" {
		newPrefix = l.prefix + "." + prefix
	}
	return NewLogger(l.level, l.output, newPrefix)
}

// Package-level convenience functions using the default logger

// LogDebug logs a debug message using the default logger
func LogDebug(msg string) { DefaultLogger().Debug(msg) }

// LogDebugf logs a formatted debug message using the default logger
func LogDebugf(format string, args ...interface{}) { DefaultLogger().Debugf(format, args...) }

// LogInfo logs an info message using the default logger
func LogInfo(msg string) { DefaultLogger().Info(msg) }

// LogInfof logs a formatted info message using the default logger
func LogInfof(format string, args ...interface{}) { DefaultLogger().Infof(format, args...) }

// LogWarn logs a warning message using the default logger
func LogWarn(msg string) { DefaultLogger().Warn(msg) }

// LogWarnf logs a formatted warning message using the default logger
func LogWarnf(format string, args ...interface{}) { DefaultLogger().Warnf(format, args...) }

// LogError logs an error message using the default logger
func LogError(msg string) { DefaultLogger().Error(msg) }

// LogErrorf logs a formatted error message using the default logger
func LogErrorf(format string, args ...interface{}) { DefaultLogger().Errorf(format, args...) }
