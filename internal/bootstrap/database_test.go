package bootstrap

import (
	"testing"
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/config"
	"github.com/eegdb/eegdb/pkg/domain"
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
	assert.Equal(t, 15*time.Minute, options.AuthTokenTTL)
	assert.Equal(t, eegcodec.BestPolicyBalanced, options.ImportBestPolicy)
	assert.Equal(t, eegcodec.BestPolicySmallest, options.CompactL2BestPolicy)
	assert.Equal(t, 3, options.CompressionCandidateConcurrency)
}
