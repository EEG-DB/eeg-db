package db

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/coldstorage"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/engine"
	"github.com/eegdb/eegdb/pkg/engine/ringbuf"
	"github.com/eegdb/eegdb/pkg/ingest"
	"github.com/eegdb/eegdb/pkg/logging"
	"github.com/eegdb/eegdb/pkg/meta"
)

var dbLog = logging.L("db")

// Database is the top-level database handle.
//
// Database coordinates the metadata and signal-storage core. File imports, events,
// quality analysis, maintenance, and process operations are exposed through
// dedicated services.
type Database struct {
	dataDir     string
	opts        Options
	store       *meta.Store
	coldStore   coldstorage.Backend
	ringbuf     *ringbuf.Manager
	wal         *engine.WAL
	memtables   *engine.MemTableManager
	edfImporter *ingest.EDFImporter
	logger      *slog.Logger
	opMu        sync.RWMutex
	closeOnce   sync.Once
	closeErr    error
	background  backgroundWorkers
	runtime     *Runtime
	maintenance *Maintenance
	events      *Events
	quality     *Quality
	imports     *Imports
}

// Open opens or creates a database at the given path.
//
// Call chain overview:
//   - create/open data directories
//   - open SQLite metadata store and indexes
//   - open WAL and MemTable manager for streaming writes
//   - create SSTable importer for file import paths
//   - recover WAL-backed hot data
//   - start optional flush, GC, and compaction loops
func Open(opts Options) (result *Database, err error) {
	defer logging.StartTimer(dbLog, "open", "data_dir", opts.DataDir)()

	applyOptionsDefaults(&opts)
	if opts.MemTableCount < 2 {
		return nil, fmt.Errorf("memtable count must be at least 2")
	}
	if err := configureSegmentDuration(opts.SegmentDurationSec); err != nil {
		return nil, err
	}

	if err := os.MkdirAll(opts.DataDir, 0755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	metaDir := filepath.Join(opts.DataDir, "meta")
	walDir := filepath.Join(opts.DataDir, "wal")
	sstableDir := filepath.Join(opts.DataDir, "sstables")

	for _, dir := range []string{metaDir, walDir, sstableDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, fmt.Errorf("create subdir: %w", err)
		}
	}

	store, err := meta.NewStore(metaDir)
	if err != nil {
		return nil, fmt.Errorf("open meta store: %w", err)
	}

	wal, err := engine.NewWAL(walDir)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open wal: %w", err), store.Close())
	}

	db := &Database{
		dataDir: opts.DataDir,
		opts:    opts,
		store:   store,
		wal:     wal,
		// TCP/memtable flush uses the same block duration, codec, and lossy settings as EDF import
		// so streamed uploads form multi-channel time blocks like ImportEDF.
		memtables: engine.NewMemTableManager(
			wal,
			sstableDir,
			opts.MemTableSize,
			opts.ImportBlockDurationMs,
			opts.ImportBlockCodec,
			opts.ImportLossyCodec,
			opts.ImportLossyParams,
			opts.MemTableCount,
		),
		edfImporter: ingest.NewEDFImporter(sstableDir, opts.ImportBlockDurationMs, opts.ImportBlockCodec, opts.ImportLossyCodec, opts.ImportLossyParams),
		logger:      dbLog,
		background:  newBackgroundWorkers(),
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, db.closeResources(false))
		}
	}()
	db.runtime = &Runtime{
		databaseID: opts.DatabaseID,
		dataDir:    db.dataDir,
		store:      store,
		memtables:  db.memtables,
		auditLog:   opts.AuditLogger,
		auth:       auth.NewService(store.TokenRepository(), opts.AuthEnabled),
	}
	db.events = &Events{store: store}
	db.quality = &Quality{
		store:               store,
		operationMu:         &db.opMu,
		queryChannelByIndex: db.QueryChannelByIndex,
	}
	db.imports = &Imports{
		dataDir:     db.dataDir,
		store:       store,
		memtables:   db.memtables,
		importer:    db.edfImporter,
		logger:      db.logger,
		operationMu: &db.opMu,
		createStudy: db.createStudy,
	}
	db.maintenance = &Maintenance{
		dataDir:           db.dataDir,
		store:             store,
		memtables:         db.memtables,
		logger:            db.logger,
		operationMu:       &db.opMu,
		gcGracePeriod:     opts.GCGracePeriod,
		retentionDays:     opts.RetentionDays,
		compactBlockCodec: opts.CompactBlockCodec,
		flushMemTable:     db.FlushMemTable,
		deleteStudy:       db.DeleteStudy,
		maybeOffload:      db.maybeOffloadSSTable,
		audit:             db.runtime.Audit,
	}

	if err := db.initColdStorage(opts.ColdStorage); err != nil {
		return nil, fmt.Errorf("cold storage: %w", err)
	}

	if opts.RingBufferWindowMs > 0 {
		window := ringbuf.WindowSamplesForMs(opts.RingBufferWindowMs, 512)
		db.ringbuf = ringbuf.NewManager(window, db.writeInt16Direct)
		db.logger.Info("ring buffer enabled", "window_ms", opts.RingBufferWindowMs, "window_samples", window)
	}

	// When a MemTable flush writes a new SSTable file, Database must attach that file
	// to the study metadata; otherwise later reads cannot discover the chunk.
	db.memtables.SetFlushCallback(func(studyID string, path string) error {
		return db.onMemTableFlushed(studyID, path)
	})

	// Recover WAL data for all existing studies
	if err := db.recoverAllStudies(); err != nil {
		dbLog.Warn("WAL recovery failed", "err", err)
		// Don't fail open - recovery is best-effort
	}
	if err := db.resumeStudyDeletions(context.Background()); err != nil {
		dbLog.Warn("resume study deletions failed", "err", err)
	}

	// Start background flush if interval is set
	if opts.FlushInterval > 0 {
		db.memtables.StartBackgroundFlush(opts.FlushInterval)
	}

	if opts.GCInterval > 0 {
		db.startBackgroundGC(opts.GCInterval)
	}

	if opts.CompactionInterval > 0 {
		db.startBackgroundCompaction(opts.CompactionInterval)
	}

	db.logger.Info("database opened", "data_dir", opts.DataDir)
	db.logger.Debug("database config",
		"memtable_size", opts.MemTableSize,
		"memtable_count", opts.MemTableCount,
		"block_duration_ms", opts.BlockDurationMs,
		"flush_interval", opts.FlushInterval)
	return db, nil
}

// Close closes the database and returns every flush or resource-release error.
func (db *Database) Close() error {
	if db == nil {
		return nil
	}
	db.closeOnce.Do(func() {
		db.closeErr = db.closeResources(true)
	})
	return db.closeErr
}

func (db *Database) closeResources(flush bool) error {
	db.logger.Info("closing database")

	db.stopBackgroundGC()
	db.stopBackgroundCompaction()

	db.opMu.Lock()
	defer db.opMu.Unlock()

	if db.memtables != nil {
		db.memtables.StopBackgroundFlush()
	}

	var errs []error
	if flush && !db.opts.SkipFlushOnClose && db.memtables != nil {
		db.logger.Info("flushing all memtables before close")
		studyIDs := db.memtables.GetAllStudyIDs()
		for _, studyID := range studyIDs {
			if err := db.FlushMemTable(context.Background(), studyID); err != nil {
				db.logger.Warn("flush on close failed", "study_id", studyID, "err", err)
				errs = append(errs, fmt.Errorf("flush study %s: %w", studyID, err))
			}
		}
	}

	if db.wal != nil {
		if err := db.wal.Close(); err != nil {
			db.logger.Warn("wal close error", "err", err)
			errs = append(errs, fmt.Errorf("close WAL: %w", err))
		}
	}
	if db.store != nil {
		if err := db.store.Close(); err != nil {
			db.logger.Warn("meta store close error", "err", err)
			errs = append(errs, fmt.Errorf("close metadata store: %w", err))
		}
	}
	db.logger.Info("database closed")
	return errors.Join(errs...)
}

// QueryChannel reads all samples for a channel from a study's SSTables and memtable
func (db *Database) QueryChannel(ctx context.Context, studyID string, channelID uint16) ([]int16, error) {
	db.logger.Debug("query channel", "study_id", studyID, "channel_id", channelID)
	manifest, err := db.store.GetSignalManifest(ctx, studyID)
	if err != nil {
		return nil, err
	}

	endIndex := manifest.EndIndex
	if endIndex == 0 {
		endIndex = ^uint64(0)
	}
	return db.QueryChannelByIndex(ctx, studyID, channelID, manifest.StartIndex, endIndex)
}

// QueryChannelByIndex reads samples for a channel within a sample index range [startIndex, endIndex).
func (db *Database) QueryChannelByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int16, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	defer logging.StartTimer(db.logger, "query_channel_by_index",
		"study_id", studyID,
		"channel_id", channelID,
		"start_index", startIndex,
		"end_index", endIndex)()

	db.logger.Debug("query channel by index",
		"study_id", studyID,
		"channel_id", channelID,
		"start_index", startIndex,
		"end_index", endIndex)
	memTables := db.memtables.GetMemTables(studyID)
	manifest, err := db.store.GetSignalManifest(ctx, studyID)
	if err != nil {
		return nil, err
	}

	var allSamples []int16

	// Sort SSTable files by their start index so high-water mark de-dup works
	// correctly when a recovery produces overlapping files.
	files := make([]domain.SSTableRef, len(manifest.SSTableFiles))
	copy(files, manifest.SSTableFiles)
	sortSSTableRefs(files)

	highWater := startIndex
	for _, ref := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if ref.Tombstone {
			continue
		}
		// Skip files whose entire range lies before what we have already read.
		if ref.IndexRange.End > 0 && ref.IndexRange.End <= highWater {
			continue
		}
		effectiveStart := highWater
		if effectiveStart < startIndex {
			effectiveStart = startIndex
		}
		reader, err := db.openSSTableReader(ref)
		if err != nil {
			db.logger.Warn("open sstable failed", "path", ref.FilePath, "err", err)
			continue
		}
		if !reader.MaybeHasChannelData(channelID, effectiveStart, endIndex) {
			reader.Close()
			continue
		}
		samples, err := reader.ReadChannelByIndex(channelID, effectiveStart, endIndex)
		reader.Close()
		if err != nil {
			db.logger.Warn("read channel by index failed",
				"channel_id", channelID,
				"path", ref.FilePath,
				"err", err)
			continue
		}
		allSamples = append(allSamples, samples...)
		if len(samples) > 0 {
			if end := effectiveStart + uint64(len(samples)); end > highWater {
				highWater = end
			}
		}
	}

	// Also read from memtable for unflushed data in range
	for _, mt := range memTables {
		memStart := highWater
		if memStart < startIndex {
			memStart = startIndex
		}
		if typed := mt.ReadTypedInt16Range(channelID, memStart, endIndex); len(typed) > 0 {
			allSamples = append(allSamples, typed...)
			highWater = memStart + uint64(len(typed))
			continue
		}
		records := mt.ReadChannelRange(channelID, memStart, endIndex)
		for _, rec := range records {
			allSamples = append(allSamples, rec.Value)
			if rec.SampleIndex+1 > highWater {
				highWater = rec.SampleIndex + 1
			}
		}
		db.logger.Debug("query channel by index: appended memtable samples", "count", len(records))
	}

	db.logger.Debug("query channel by index complete",
		"study_id", studyID,
		"channel_id", channelID,
		"sample_count", len(allSamples))
	return allSamples, nil
}

// QueryChannelRange reads samples for a channel within a time range (in microseconds).
// Converts time to sample index using the channel's sample rate, then delegates to QueryChannelByIndex.
func (db *Database) QueryChannelRange(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]int16, error) {
	db.logger.Debug("query channel range",
		"study_id", studyID,
		"channel_id", channelID,
		"start_time", startTime,
		"end_time", endTime)
	channel, err := db.store.GetChannelDefinition(ctx, studyID, channelID)
	if err != nil {
		return nil, err
	}

	// Convert time range to index range using sample rate
	sampleRate := channel.SampleRate
	if sampleRate <= 0 {
		sampleRate = 512
	}
	startIndex := uint64(float64(startTime) * sampleRate / 1e6)
	endIndex := uint64(float64(endTime) * sampleRate / 1e6)

	return db.QueryChannelByIndex(ctx, studyID, channelID, startIndex, endIndex)
}

// QueryChannelInt24 reads all int24 samples for a channel.
func (db *Database) QueryChannelInt24(ctx context.Context, studyID string, channelID uint16) ([]int32, error) {
	manifest, err := db.store.GetSignalManifest(ctx, studyID)
	if err != nil {
		return nil, err
	}
	endIndex := manifest.EndIndex
	if endIndex == 0 {
		endIndex = ^uint64(0)
	}
	return db.QueryChannelInt24ByIndex(ctx, studyID, channelID, manifest.StartIndex, endIndex)
}

// QueryChannelInt24ByIndex reads int24 samples in sample index range [startIndex, endIndex).
func (db *Database) QueryChannelInt24ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	memTables := db.memtables.GetMemTables(studyID)
	manifest, err := db.store.GetSignalManifest(ctx, studyID)
	if err != nil {
		return nil, err
	}

	var allSamples []int32
	files := make([]domain.SSTableRef, len(manifest.SSTableFiles))
	copy(files, manifest.SSTableFiles)
	sortSSTableRefs(files)

	highWater := startIndex
	for _, ref := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if ref.Tombstone {
			continue
		}
		if ref.IndexRange.End > 0 && ref.IndexRange.End <= highWater {
			continue
		}
		effectiveStart := highWater
		if effectiveStart < startIndex {
			effectiveStart = startIndex
		}
		reader, err := db.openSSTableReader(ref)
		if err != nil {
			db.logger.Warn("open sstable failed", "path", ref.FilePath, "err", err)
			continue
		}
		samples, err := reader.ReadChannelInt24ByIndex(channelID, effectiveStart, endIndex)
		reader.Close()
		if err != nil {
			db.logger.Warn("read int24 channel by index failed",
				"channel_id", channelID,
				"path", ref.FilePath,
				"err", err)
			continue
		}
		allSamples = append(allSamples, samples...)
		if len(samples) > 0 {
			if end := effectiveStart + uint64(len(samples)); end > highWater {
				highWater = end
			}
		}
	}

	for _, mt := range memTables {
		memStart := highWater
		if memStart < startIndex {
			memStart = startIndex
		}
		if typed := mt.ReadTypedInt24Range(channelID, memStart, endIndex); len(typed) > 0 {
			allSamples = append(allSamples, typed...)
			highWater = memStart + uint64(len(typed))
		} else {
			// Fallback: sparse int16 memtable widened to int32.
			records := mt.ReadChannelRange(channelID, memStart, endIndex)
			for _, rec := range records {
				allSamples = append(allSamples, int32(rec.Value))
				if rec.SampleIndex+1 > highWater {
					highWater = rec.SampleIndex + 1
				}
			}
		}
	}
	return allSamples, nil
}

// QueryChannelInt24Range reads int24 samples in a time range (microseconds).
func (db *Database) QueryChannelInt24Range(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]int32, error) {
	channel, err := db.store.GetChannelDefinition(ctx, studyID, channelID)
	if err != nil {
		return nil, err
	}
	sampleRate := channel.SampleRate
	if sampleRate <= 0 {
		sampleRate = 512
	}
	startIndex := uint64(float64(startTime) * sampleRate / 1e6)
	endIndex := uint64(float64(endTime) * sampleRate / 1e6)
	return db.QueryChannelInt24ByIndex(ctx, studyID, channelID, startIndex, endIndex)
}
