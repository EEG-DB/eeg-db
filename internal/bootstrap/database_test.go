package bootstrap

import (
	"testing"
	"time"

	"github.com/EEG-DB/eeg-db/pkg/config"
	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDBOptionsMapsValidatedConfiguration(t *testing.T) {
	options, err := DBOptions(config.Default())
	require.NoError(t, err)
	assert.Equal(t, "./data", options.DataDir)
	assert.Equal(t, 60.0, options.MaxBlockDurationSec)
	assert.Equal(t, domain.DefaultCompactionTargetFileSize, options.CompactionTargetFileSize)
	assert.Equal(t, 5*time.Minute, options.FlushInterval)
	assert.Equal(t, time.Hour, options.GCInterval)
	assert.Equal(t, 24*time.Hour, options.GCGracePeriod)
	cfg := config.Default()
	cfg.Storage.MaxBlockDurationSec = 30.5
	adaptive, err := DBOptions(cfg)
	require.NoError(t, err)
	assert.Equal(t, 30.5, adaptive.MaxBlockDurationSec)
	serverOptions, err := ServerOptions(config.Default())
	require.NoError(t, err)
	assert.Equal(t, time.Duration(0), serverOptions.SessionIdleTimeout)
	assert.Equal(t, eegcodec.BlockCodecSmallest, options.CompactL2BlockCodec)
}
