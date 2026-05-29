package common

import (
	"log/slog"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseLevel(t *testing.T) {
	assert.Equal(t, slog.LevelDebug, ParseLevel("debug"))
	assert.Equal(t, slog.LevelInfo, ParseLevel(""))
	assert.Equal(t, slog.LevelWarn, ParseLevel("WARN"))
	assert.Equal(t, slog.LevelError, ParseLevel("error"))
}

func TestInitAndSetLevel(t *testing.T) {
	Init(LogConfig{Level: slog.LevelInfo, Output: os.Stderr})
	SetLevel(slog.LevelDebug)
	assert.Equal(t, slog.LevelDebug, Level())
}

func TestLComponent(t *testing.T) {
	Init(LogConfig{Level: slog.LevelInfo, Output: os.Stderr})
	log := L("test.component")
	require.NotNil(t, log)
}
