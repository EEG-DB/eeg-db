package bootstrap

import (
	"testing"
	"time"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	domain "github.com/EEG-DB/eegdb-storage"
	"github.com/EEG-DB/eeg-db/pkg/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDBOptionsMapsValidatedConfiguration(t *testing.T) {
	options, err := DBOptions(config.Default())
	require.NoError(t, err)
	assert.Equal(t, "./data", options.DataDir)
	assert.Equal(t, uint32(1000), options.WindowDurationMs)
	assert.Equal(t, uint32(10000), options.ImportWindowDurationMs)
	assert.Equal(t, domain.DefaultCompactionTargetFileSize, options.CompactionTargetFileSize)
	assert.Equal(t, 5*time.Minute, options.FlushInterval)
	assert.Equal(t, time.Hour, options.GCInterval)
	assert.Equal(t, 24*time.Hour, options.GCGracePeriod)
	assert.False(t, options.FlushAutoWindowDuration)
	cfg := config.Default()
	cfg.Storage.FlushAutoWindowDuration = true
	cfg.Storage.MaxBlockDurationMs = 30000
	adaptive, err := DBOptions(cfg)
	require.NoError(t, err)
	assert.True(t, adaptive.FlushAutoWindowDuration)
	assert.Equal(t, uint32(30000), adaptive.WindowDurationMs)
	serverOptions, err := ServerOptions(config.Default())
	require.NoError(t, err)
	assert.Equal(t, 15*time.Minute, serverOptions.SessionIdleTimeout)
	assert.Equal(t, eegcodec.BlockCodecBalanced, options.ImportBlockCodec)
	assert.Equal(t, eegcodec.BlockCodecSmallest, options.CompactL2BlockCodec)
}
