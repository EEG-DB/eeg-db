package config

import (
	"fmt"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/coldstorage"
	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/db"
)

func defaultStorageConfig() StorageConfig {
	def := db.DefaultOptions()
	return StorageConfig{
		DataDir:               def.DataDir,
		MemTableSize:          def.MemTableSize,
		BlockDurationMs:       def.BlockDurationMs,
		ImportBlockDurationMs: def.ImportBlockDurationMs,
		SegmentDurationSec:    def.SegmentDurationSec,
		FlushInterval:         def.FlushInterval.String(),
		CompactionInterval:    "1h",
	}
}

// DBOptions converts the storage, GC, cold-storage, and authentication sections
// into the database runtime options used by application bootstrap.
func (c *Config) DBOptions() (db.Options, error) {
	flush, err := parseNonNegativeDuration(c.Storage.FlushInterval, "storage.flush_interval")
	if err != nil {
		return db.Options{}, err
	}
	gcInt, err := parseNonNegativeDuration(c.GC.Interval, "gc.interval")
	if err != nil {
		return db.Options{}, err
	}
	gcGrace, err := parseNonNegativeDuration(c.GC.GracePeriod, "gc.grace_period")
	if err != nil {
		return db.Options{}, err
	}
	compactInt, err := parseNonNegativeDuration(c.Storage.CompactionInterval, "storage.compaction_interval")
	if err != nil {
		return db.Options{}, err
	}
	flushCodec, err := parseBlockCodecOr(c.Storage.FlushBlockCodec, eegcodec.BlockCodecLZ4, "storage.flush_block_codec")
	if err != nil {
		return db.Options{}, err
	}
	importCodec, err := parseBlockCodecOr(c.Storage.ImportBlockCodec, eegcodec.BlockCodecBest, "storage.import_block_codec")
	if err != nil {
		return db.Options{}, err
	}
	compactCodec, err := parseBlockCodecOr(c.Storage.CompactBlockCodec, eegcodec.BlockCodecZstd, "storage.compact_block_codec")
	if err != nil {
		return db.Options{}, err
	}
	lossyCodec, lossyParams, err := parseLossyCodecConfigOr(c.Storage.ImportLossyCodec, eegcodec.LossyCodecNone, "storage.import_lossy_codec")
	if err != nil {
		return db.Options{}, err
	}

	flushMaxMs := c.Storage.MaxBlockDurationMs
	if flushMaxMs == 0 {
		flushMaxMs = c.Storage.BlockDurationMs
	}
	importBlockMs := c.Storage.ImportBlockDurationMs
	if importBlockMs == 0 {
		importBlockMs = c.Storage.ImportMaxBlockDurationMs
	}
	if importBlockMs == 0 {
		importBlockMs = flushMaxMs
	}

	return db.Options{
		DataDir:               c.Storage.DataDir,
		MemTableSize:          c.Storage.MemTableSize,
		BlockDurationMs:       flushMaxMs,
		ImportBlockDurationMs: importBlockMs,
		FlushInterval:         flush,
		GCInterval:            gcInt,
		GCGracePeriod:         gcGrace,
		RetentionDays:         c.GC.RetentionDays,
		CompactionInterval:    compactInt,
		FlushBlockCodec:       flushCodec,
		ImportBlockCodec:      importCodec,
		CompactBlockCodec:     compactCodec,
		ImportLossyCodec:      lossyCodec,
		ImportLossyParams:     lossyParams,
		SegmentDurationSec:    segmentDurationOrDefault(c.Storage.SegmentDurationSec),
		RingBufferWindowMs:    c.Storage.RingBufferWindowMs,
		ColdStorage: db.ColdStorageOptions{
			Enabled:      c.ColdStorage.Enabled,
			Provider:     c.ColdStorage.Provider,
			LocalDir:     coldLocalDir(c),
			OffloadLevel: coldOffloadLevel(c),
			S3: coldstorage.S3Config{
				Bucket:    c.ColdStorage.S3.Bucket,
				Region:    c.ColdStorage.S3.Region,
				Prefix:    c.ColdStorage.S3.Prefix,
				Endpoint:  c.ColdStorage.S3.Endpoint,
				AccessKey: c.ColdStorage.S3.AccessKey,
				SecretKey: c.ColdStorage.S3.SecretKey,
			},
		},
		AuthEnabled: c.Auth.Enabled,
	}, nil
}

func coldLocalDir(c *Config) string {
	if c.ColdStorage.LocalDir != "" {
		return c.ColdStorage.LocalDir
	}
	if c.Storage.DataDir != "" {
		return c.Storage.DataDir + "/cold"
	}
	return "./data/cold"
}

func coldOffloadLevel(c *Config) int {
	if c.ColdStorage.OffloadLevel > 0 {
		return c.ColdStorage.OffloadLevel
	}
	return 2
}

func parseLossyCodecConfigOr(s string, def eegcodec.LossyCodec, field string) (eegcodec.LossyCodec, eegcodec.LossyParams, error) {
	params := eegcodec.DefaultLossyParams()
	if s == "" {
		return def, params, nil
	}
	c, p, err := eegcodec.ParseLossyCodecConfig(s)
	if err != nil {
		return def, params, fmt.Errorf("%s: %w", field, err)
	}
	return c, p, nil
}

func segmentDurationOrDefault(sec float64) float64 {
	if sec <= 0 {
		return common.DefaultSegmentDurationSec
	}
	return sec
}

func parseBlockCodecOr(s string, def eegcodec.BlockCodec, field string) (eegcodec.BlockCodec, error) {
	if s == "" {
		return def, nil
	}
	c, err := eegcodec.ParseBlockCodec(s)
	if err != nil {
		return def, fmt.Errorf("%s: %w", field, err)
	}
	return c, nil
}
