package bootstrap

import (
	"fmt"
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/coldstorage"
	"github.com/eegdb/eegdb/pkg/config"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/domain"
)

// DBOptions converts validated configuration into database runtime options.
func DBOptions(cfg config.Config) (db.Options, error) {
	authTokenTTL, err := time.ParseDuration(cfg.Auth.AccessTokenTTL)
	if err != nil || authTokenTTL <= 0 || authTokenTTL > config.MaxAccessTokenTTL {
		return db.Options{}, fmt.Errorf("auth.access_token_ttl must be a positive duration no greater than %s", config.MaxAccessTokenTTL)
	}
	flush, err := nonNegativeDuration(cfg.Storage.FlushInterval, "storage.flush_interval")
	if err != nil {
		return db.Options{}, err
	}
	gcInterval, err := nonNegativeDuration(cfg.GC.Interval, "gc.interval")
	if err != nil {
		return db.Options{}, err
	}
	gcGrace, err := nonNegativeDuration(cfg.GC.GracePeriod, "gc.grace_period")
	if err != nil {
		return db.Options{}, err
	}
	compaction, err := nonNegativeDuration(cfg.Storage.CompactionInterval, "storage.compaction_interval")
	if err != nil {
		return db.Options{}, err
	}
	flushCodec, err := blockCodec(cfg.Storage.FlushBlockCodec, eegcodec.BlockCodecLZ4, "storage.flush_block_codec")
	if err != nil {
		return db.Options{}, err
	}
	importCodec, err := blockCodec(cfg.Storage.ImportBlockCodec, eegcodec.BlockCodecBest, "storage.import_block_codec")
	if err != nil {
		return db.Options{}, err
	}
	compactCodec, err := blockCodec(cfg.Storage.CompactBlockCodec, eegcodec.BlockCodecZstd, "storage.compact_block_codec")
	if err != nil {
		return db.Options{}, err
	}
	compactL2Codec, err := blockCodec(cfg.Storage.CompactL2BlockCodec, eegcodec.BlockCodecBest, "storage.compact_l2_block_codec")
	if err != nil {
		return db.Options{}, err
	}
	importBestPolicy, err := eegcodec.ParseBestPolicy(cfg.Storage.ImportBestPolicy)
	if err != nil {
		return db.Options{}, fmt.Errorf("storage.import_best_policy: %w", err)
	}
	compactL2BestPolicy, err := eegcodec.ParseBestPolicy(cfg.Storage.CompactL2BestPolicy)
	if err != nil {
		return db.Options{}, fmt.Errorf("storage.compact_l2_best_policy: %w", err)
	}
	lossyCodec, lossyParams, err := lossyCodec(cfg.Storage.ImportLossyCodec)
	if err != nil {
		return db.Options{}, fmt.Errorf("storage.import_lossy_codec: %w", err)
	}
	segmentDuration := cfg.Storage.SegmentDurationSec
	if segmentDuration <= 0 {
		segmentDuration = domain.DefaultSegmentDurationSec
	}
	localDir := cfg.ColdStorage.LocalDir
	if localDir == "" {
		localDir = cfg.Storage.DataDir + "/cold"
	}
	offloadLevel := cfg.ColdStorage.OffloadLevel
	if offloadLevel <= 0 {
		offloadLevel = 2
	}
	return db.Options{
		DataDir:                         cfg.Storage.DataDir,
		MemTableSize:                    cfg.Storage.MemTableSize,
		MemTableCount:                   cfg.Storage.MemTableCount,
		WindowDurationMs:                cfg.Storage.MaxWindowDurationMs,
		ImportWindowDurationMs:          cfg.Storage.ImportMaxWindowDurationMs,
		ImportAutoWindowDuration:        cfg.Storage.ImportAutoWindowDuration,
		FlushInterval:                   flush,
		GCInterval:                      gcInterval,
		GCGracePeriod:                   gcGrace,
		RetentionDays:                   cfg.GC.RetentionDays,
		CompactionInterval:              compaction,
		FlushBlockCodec:                 flushCodec,
		ImportBlockCodec:                importCodec,
		CompactBlockCodec:               compactCodec,
		CompactL2BlockCodec:             compactL2Codec,
		ImportBestPolicy:                importBestPolicy,
		CompactL2BestPolicy:             compactL2BestPolicy,
		CompressionCandidateConcurrency: cfg.Storage.CompressionCandidateConcurrency,
		CompactionTargetFileSize:        cfg.Storage.CompactionTargetFileSize,
		ImportLossyCodec:                lossyCodec,
		ImportLossyParams:               lossyParams,
		SegmentDurationSec:              segmentDuration,
		RingBufferWindowMs:              cfg.Storage.RingBufferWindowMs,
		ColdStorage: db.ColdStorageOptions{
			Enabled:      cfg.ColdStorage.Enabled,
			Provider:     cfg.ColdStorage.Provider,
			LocalDir:     localDir,
			OffloadLevel: offloadLevel,
			S3: coldstorage.S3Config{
				Bucket: cfg.ColdStorage.S3.Bucket, Region: cfg.ColdStorage.S3.Region,
				Prefix: cfg.ColdStorage.S3.Prefix, Endpoint: cfg.ColdStorage.S3.Endpoint,
				AccessKey: cfg.ColdStorage.S3.AccessKey, SecretKey: cfg.ColdStorage.S3.SecretKey,
			},
		},
		AuthEnabled:  cfg.Auth.Enabled,
		AuthTokenTTL: authTokenTTL,
	}, nil
}

// HTTPServices composes the dependencies consumed by the HTTP transport.
func HTTPServices(database *db.Database) application.HTTPServices {
	runtime := database.Runtime()
	signalQueries := application.NewSignalQueryService(database, database)
	multiSignalQueries := application.NewMultiSignalQueryService(database, signalQueries)
	qualityService := application.NewQualityService(database, database.Quality())
	eventService := application.NewEventService(database.Events())
	return application.HTTPServices{
		StudyService: database,
		FileTransferService: application.NewFileTransferService(
			database, database.Imports(), newLocalFileTransferBackend(runtime.DataDir(), database.GetStudyRecord),
		),
		SignalQueryService:      signalQueries,
		MultiSignalQueryService: multiSignalQueries,
		SignalWriteService:      database,
		EventService:            eventService, QualityService: qualityService,
		MaintenanceService: database.Maintenance(), RuntimeService: runtime,
		AnalysisService:      application.NewAnalysisService(database, eventService, multiSignalQueries, qualityService),
		ChannelExportService: application.NewChannelExportService(database, signalQueries),
	}
}

// CommandServices composes the use cases consumed by one-shot CLI commands.
func CommandServices(database *db.Database) application.CommandServices {
	runtime := database.Runtime()
	return application.CommandServices{
		StudyMetadataReader: database,
		EDFImportService: application.NewFileTransferService(
			database, database.Imports(), newLocalFileTransferBackend(runtime.DataDir(), database.GetStudyRecord),
		),
		SignalQueryService: application.NewSignalQueryService(database, database),
	}
}

// TCPServices composes the dependencies consumed by the TCP transport.
func TCPServices(database *db.Database) application.TCPServices {
	runtime := database.Runtime()
	eventService := application.NewEventService(database.Events())
	return application.TCPServices{
		StudyService:          database,
		SignalReadService:     database,
		SignalQueryService:    application.NewSignalQueryService(database, database),
		TCPSignalWriteService: database,
		TCPEventService:       eventService, RuntimeService: runtime,
	}
}

func nonNegativeDuration(value, field string) (time.Duration, error) {
	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", field, err)
	}
	if duration < 0 {
		return 0, fmt.Errorf("%s must be non-negative", field)
	}
	return duration, nil
}

func blockCodec(value string, fallback eegcodec.BlockCodec, field string) (eegcodec.BlockCodec, error) {
	if value == "" {
		return fallback, nil
	}
	codec, err := eegcodec.ParseBlockCodec(value)
	if err != nil {
		return fallback, fmt.Errorf("%s: %w", field, err)
	}
	return codec, nil
}

func lossyCodec(value string) (eegcodec.LossyCodec, eegcodec.LossyParams, error) {
	if value == "" {
		return eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams(), nil
	}
	return eegcodec.ParseLossyCodecConfig(value)
}
