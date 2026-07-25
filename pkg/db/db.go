package db

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/audit"
	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/coldstorage"
	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/engine"
	"github.com/eegdb/eegdb/pkg/engine/ringbuf"
	"github.com/eegdb/eegdb/pkg/ingest"
	"github.com/eegdb/eegdb/pkg/meta"
	"github.com/eegdb/eegdb/pkg/sstable"
)

var dbLog = common.L("db")

// DB is the top-level database handle.
//
// Treat DB as the service-layer facade: HTTP and TCP handlers call DB methods,
// while DB coordinates metadata (SQLite), hot writes (WAL + MemTable), durable
// chunks (SSTable), auth, audit, cold storage, and background maintenance.
// Lower layers should not know about HTTP/TCP protocol details.
type DB struct {
	dataDir     string
	opts        Options
	store       *meta.Store
	index       *meta.Index
	eventIndex  *meta.EventIndex
	auditLog    *audit.Logger
	auth        *auth.Service
	coldStore   coldstorage.Backend
	ringbuf     *ringbuf.Manager
	wal         *engine.WAL
	memtables   *engine.MemTableManager
	importer    *ingest.EDFImporter
	logger      *slog.Logger
	opMu        sync.RWMutex
	gcStop      chan struct{}
	gcOnce      sync.Once
	gcWg        sync.WaitGroup
	compactStop chan struct{}
	compactOnce sync.Once
	compactWg   sync.WaitGroup
}

// Options configures the database
type Options struct {
	DataDir               string
	MemTableSize          int64               // max memtable size in bytes
	BlockDurationMs       uint32              // max memtable/stream block span (ms); continuous data fills one block up to this
	ImportBlockDurationMs uint32              // max EDF import block span (ms); continuous import uses one block up to this
	FlushInterval         time.Duration       // automatic flush interval (0 = disabled)
	SkipFlushOnClose      bool                // test hook: leave WAL data for recovery on next open
	GCInterval            time.Duration       // background physical GC interval (0 = disabled)
	GCGracePeriod         time.Duration       // delay after tombstone before os.Remove
	RetentionDays         int                 // delete studies older than this (0 = disabled)
	CompactionInterval    time.Duration       // background L0→L1 compaction (0 = disabled)
	FlushBlockCodec       eegcodec.BlockCodec // memtable flush (default LZ4)
	ImportBlockCodec      eegcodec.BlockCodec // EDF import (default best)
	ImportLossyCodec      eegcodec.LossyCodec // EDF/TCP import lossy (none|dwt|dct|uv*)
	ImportLossyParams     eegcodec.LossyParams
	CompactBlockCodec     eegcodec.BlockCodec // L0→L1 compaction (default Zstd)
	SegmentDurationSec    float64             // delta+bitpack window in seconds (default 1s)
	RingBufferWindowMs    int                 // multi-channel align window (0 = disabled)
	ColdOffloadLevel      int                 // offload SSTables at this level+ (0 = disabled)
	ColdStorage           ColdStorageOptions
	AuthEnabled           bool
	AuditEnabled          bool
	AuditConfigured       bool
	AuditMaxSizeMB        int64
	AuditMaxBackups       int
}

// DefaultOptions returns sensible defaults
func DefaultOptions() Options {
	return Options{
		DataDir:               "./data",
		MemTableSize:          64 * 1024 * 1024, // 64MB
		BlockDurationMs:       common.DefaultBlockDurationMs,
		ImportBlockDurationMs: common.DefaultImportBlockDurationMs,
		FlushInterval:         5 * time.Minute, // auto-flush every 5 minutes
		GCInterval:            time.Hour,
		GCGracePeriod:         24 * time.Hour,
		FlushBlockCodec:       eegcodec.BlockCodecLZ4,
		ImportBlockCodec:      eegcodec.BlockCodecBest,
		ImportLossyCodec:      eegcodec.LossyCodecNone,
		ImportLossyParams:     eegcodec.DefaultLossyParams(),
		CompactBlockCodec:     eegcodec.BlockCodecZstd,
		SegmentDurationSec:    common.DefaultSegmentDurationSec,
		AuditEnabled:          true,
		AuditConfigured:       true,
		AuditMaxSizeMB:        100,
		AuditMaxBackups:       10,
	}
}

func applyOptionsDefaults(opts *Options) {
	def := DefaultOptions()
	if opts.DataDir == "" {
		opts.DataDir = def.DataDir
	}
	if opts.MemTableSize == 0 {
		opts.MemTableSize = def.MemTableSize
	}
	if opts.BlockDurationMs == 0 {
		opts.BlockDurationMs = def.BlockDurationMs
	}
	if opts.ImportBlockDurationMs == 0 {
		opts.ImportBlockDurationMs = def.ImportBlockDurationMs
	}
	if opts.SegmentDurationSec <= 0 {
		opts.SegmentDurationSec = def.SegmentDurationSec
	}
	if !opts.AuditConfigured {
		opts.AuditEnabled = def.AuditEnabled
		opts.AuditConfigured = true
		opts.AuditMaxSizeMB = def.AuditMaxSizeMB
		opts.AuditMaxBackups = def.AuditMaxBackups
	}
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
func Open(opts Options) (*DB, error) {
	defer common.StartTimer(dbLog, "open", "data_dir", opts.DataDir)()

	applyOptionsDefaults(&opts)
	eegcodec.SetSegmentDurationSec(opts.SegmentDurationSec)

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

	index := meta.NewIndex(store.DB())
	eventIndex := meta.NewEventIndex(store.DB())
	var auditLog *audit.Logger
	if opts.AuditEnabled {
		auditLog = audit.NewRotatingLogger(
			filepath.Join(opts.DataDir, "audit.log"),
			opts.AuditMaxSizeMB,
			opts.AuditMaxBackups,
		)
	}

	wal, err := engine.NewWAL(walDir)
	if err != nil {
		return nil, fmt.Errorf("open wal: %w", err)
	}

	db := &DB{
		dataDir:    opts.DataDir,
		opts:       opts,
		store:      store,
		index:      index,
		eventIndex: eventIndex,
		auditLog:   auditLog,
		auth:       auth.NewService(store.DB(), opts.AuthEnabled),
		wal:        wal,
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
		),
		importer:    ingest.NewEDFImporter(sstableDir, opts.ImportBlockDurationMs, opts.ImportBlockCodec, opts.ImportLossyCodec, opts.ImportLossyParams),
		logger:      dbLog,
		gcStop:      make(chan struct{}),
		compactStop: make(chan struct{}),
	}

	if err := db.ensureEventIndex(); err != nil {
		return nil, fmt.Errorf("event index: %w", err)
	}
	if err := db.initColdStorage(opts.ColdStorage); err != nil {
		return nil, fmt.Errorf("cold storage: %w", err)
	}

	if opts.RingBufferWindowMs > 0 {
		window := ringbuf.WindowSamplesForMs(opts.RingBufferWindowMs, 512)
		db.ringbuf = ringbuf.NewManager(window, db.writeInt16Direct)
		db.logger.Info("ring buffer enabled", "window_ms", opts.RingBufferWindowMs, "window_samples", window)
	}

	// When a MemTable flush writes a new SSTable file, DB must attach that file
	// to the study metadata; otherwise later reads cannot discover the chunk.
	db.memtables.SetFlushCallback(func(studyID string, path string) error {
		return db.onMemTableFlushed(studyID, path)
	})

	// Recover WAL data for all existing studies
	if err := db.recoverAllStudies(); err != nil {
		dbLog.Warn("WAL recovery failed", "err", err)
		// Don't fail open - recovery is best-effort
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
		"block_duration_ms", opts.BlockDurationMs,
		"flush_interval", opts.FlushInterval)
	return db, nil
}

// Auth returns the API token auth service.
func (db *DB) Auth() *auth.Service {
	return db.auth
}

// recoverAllStudies recovers WAL data for all existing studies
func (db *DB) recoverAllStudies() error {
	studies := db.store.GetAll()
	if len(studies) == 0 {
		return nil
	}

	dbLog.Info("recovering WAL", "study_count", len(studies))
	for _, study := range studies {
		// Cache channel defs so auto-flush during/after recovery writes valid SSTables.
		if len(study.Channels) > 0 {
			db.memtables.SetStudyChannels(study.StudyID, study.Channels)
			if db.ringbuf != nil {
				ids := make([]uint16, len(study.Channels))
				for i, ch := range study.Channels {
					ids[i] = ch.ChannelID
				}
				db.ringbuf.RegisterStudy(study.StudyID, ids)
			}
		}
		if err := db.memtables.Recover(study.StudyID, study.Channels); err != nil {
			dbLog.Warn("recover study failed", "study_id", study.StudyID, "err", err)
			// Continue recovering other studies
		}
	}
	return nil
}

// onMemTableFlushed is called after a memtable is flushed to SSTable
func (db *DB) onMemTableFlushed(studyID string, path string) error {
	study, err := db.store.Get(studyID)
	if err != nil {
		dbLog.Error("flush callback: study not found, SSTable metadata not updated", "study_id", studyID, "path", path, "err", err)
		return err
	}

	ref := common.SSTableRef{FilePath: path, Level: 0, CreatedAt: time.Now().UTC()}
	if reader, err := sstable.NewReader(path); err == nil {
		header := reader.Header()
		ref.IndexRange = common.IndexRange{Start: header.MinIndex, End: header.MaxIndex}
		ref.NumBlocks = reader.BlockCount()
		reader.Close()
	}
	if fi, err := os.Stat(path); err == nil {
		ref.DataSize = fi.Size()
	}

	study.SSTableFiles = append(study.SSTableFiles, ref)
	if ref.IndexRange.End > study.EndIndex {
		study.EndIndex = ref.IndexRange.End
	}
	if study.NumSamples < int64(ref.IndexRange.End) {
		study.NumSamples = int64(ref.IndexRange.End)
	}

	if err := db.store.Update(study); err != nil {
		dbLog.Error("flush callback: update study failed", "study_id", studyID, "err", err)
		return err
	}

	dbLog.Info("flush callback: updated study", "study_id", studyID, "sstable_path", path)
	return nil
}

// Close closes the database
func (db *DB) Close() error {
	db.logger.Info("closing database")

	db.stopBackgroundGC()
	db.stopBackgroundCompaction()

	// Stop background flush
	db.memtables.StopBackgroundFlush()

	if !db.opts.SkipFlushOnClose {
		db.logger.Info("flushing all memtables before close")
		studyIDs := db.memtables.GetAllStudyIDs()
		for _, studyID := range studyIDs {
			if err := db.FlushMemTable(studyID); err != nil {
				db.logger.Warn("flush on close failed", "study_id", studyID, "err", err)
			}
		}
	}

	if db.wal != nil {
		if err := db.wal.Close(); err != nil {
			db.logger.Warn("wal close error", "err", err)
		}
	}
	if db.store != nil {
		if err := db.store.Close(); err != nil {
			db.logger.Warn("meta store close error", "err", err)
		}
	}
	db.logger.Info("database closed")
	return nil
}

// CreateStudy creates a new study. If study.StudyID is empty the server assigns
// a snowflake ID; otherwise the caller-supplied ID is used as-is (internal use only).
func (db *DB) CreateStudy(study *common.Study) error {
	db.opMu.RLock()
	defer db.opMu.RUnlock()
	return db.createStudy(study)
}

func (db *DB) createStudy(study *common.Study) error {
	if study.StudyID == "" {
		studyID, err := common.GenerateStudyID()
		if err != nil {
			db.logger.Error("generate study ID failed", "err", err)
			return fmt.Errorf("generate study ID: %w", err)
		}
		study.StudyID = studyID
	}
	if study.CreatedAt.IsZero() {
		study.CreatedAt = time.Now().UTC()
	}

	if err := db.store.CreateWithIndex(study, db.index); err != nil {
		db.logger.Error("create study failed", "study_id", study.StudyID, "err", err)
		return fmt.Errorf("store study: %w", err)
	}
	if len(study.Events) > 0 {
		if err := db.eventIndex.ReplaceStudyEvents(study.StudyID, study.Events); err != nil {
			return fmt.Errorf("index events: %w", err)
		}
	}

	// Cache channels so auto-flush can write a valid SSTable channel directory.
	if len(study.Channels) > 0 {
		db.memtables.SetStudyChannels(study.StudyID, study.Channels)
	}
	if db.ringbuf != nil && len(study.Channels) > 0 {
		ids := make([]uint16, len(study.Channels))
		for i, ch := range study.Channels {
			ids[i] = ch.ChannelID
		}
		db.ringbuf.RegisterStudy(study.StudyID, ids)
	}
	db.logger.Info("study created", "study_id", study.StudyID)
	auditDetail := map[string]interface{}{
		"channels": len(study.Channels),
	}
	if study.SourceFile != nil {
		auditDetail["source_uri"] = study.SourceFile.SourceURI
		auditDetail["original_name"] = study.SourceFile.OriginalName
		auditDetail["sha256"] = study.SourceFile.SHA256
		auditDetail["size_bytes"] = study.SourceFile.SizeBytes
		auditDetail["imported_by"] = study.SourceFile.ImportedBy
		auditDetail["software_version"] = study.SourceFile.SoftwareVersion
		auditDetail["format"] = study.SourceFile.Format
	}
	db.auditLog.Log("create_study", study.StudyID, auditDetail)
	return nil
}

// GetStudy retrieves a study by ID
func (db *DB) GetStudy(studyID string) (*common.Study, error) {
	study, err := db.store.Get(studyID)
	if err != nil {
		db.logger.Warn("get study failed", "study_id", studyID, "err", err)
		return nil, err
	}
	db.logger.Debug("study retrieved", "study_id", studyID)
	return study, nil
}

// UpdateStudy updates a study
func (db *DB) UpdateStudy(study *common.Study) error {
	db.opMu.RLock()
	defer db.opMu.RUnlock()

	if err := db.store.UpdateWithIndex(study, db.index); err != nil {
		db.logger.Error("update study failed", "study_id", study.StudyID, "err", err)
		return err
	}
	if len(study.Channels) > 0 {
		db.memtables.SetStudyChannels(study.StudyID, study.Channels)
	}
	db.logger.Info("study updated", "study_id", study.StudyID)
	return nil
}

func (db *DB) validateWriteTarget(studyID string, channelID uint16, dataType uint8) error {
	study, err := db.store.Get(studyID)
	if err != nil {
		return err
	}
	for _, ch := range study.Channels {
		if ch.ChannelID != channelID {
			continue
		}
		if ch.DataType != 0 && dataType != 0 && ch.DataType != dataType {
			return fmt.Errorf("channel %d data type mismatch: study has %d, write has %d", channelID, ch.DataType, dataType)
		}
		return nil
	}
	return fmt.Errorf("channel %d not found in study %s", channelID, studyID)
}

// DeleteStudy logically deletes a study: tombstones SSTable files, enqueues
// physical GC, drops the memtable, then removes catalog metadata.
func (db *DB) DeleteStudy(studyID string) error {
	return db.DeleteStudyWithAuditDetail(studyID, nil)
}

// DeleteStudyWithAuditDetail deletes a study and appends extra context to the audit record.
func (db *DB) DeleteStudyWithAuditDetail(studyID string, detail map[string]interface{}) error {
	db.opMu.RLock()
	defer db.opMu.RUnlock()

	study, err := db.store.Get(studyID)
	sstableCount := 0
	var sourceHash string
	if err == nil {
		sstableCount = len(study.SSTableFiles)
		if study.SourceFile != nil {
			sourceHash = study.SourceFile.SHA256
		}
		if flushErr := db.FlushMemTable(studyID); flushErr != nil {
			db.logger.Error("flush before delete failed", "study_id", studyID, "err", flushErr)
			return fmt.Errorf("flush before delete: %w", flushErr)
		}
		// FlushMemTable can append a new SSTableRef; reload before tombstoning.
		study, err = db.store.Get(studyID)
		if err != nil {
			return err
		}
		deletedAt := time.Now().UTC()
		for _, ref := range study.SSTableFiles {
			if ref.FilePath == "" {
				continue
			}
			if _, statErr := os.Stat(ref.FilePath); statErr == nil {
				if err := sstable.MarkTombstone(ref.FilePath); err != nil {
					db.logger.Error("tombstone sstable failed", "study_id", studyID, "path", ref.FilePath, "err", err)
					return fmt.Errorf("tombstone sstable: %w", err)
				}
			} else if !errors.Is(statErr, os.ErrNotExist) {
				return fmt.Errorf("stat sstable: %w", statErr)
			}
			if err := db.store.EnqueueGC(ref.FilePath, deletedAt); err != nil {
				return fmt.Errorf("enqueue gc: %w", err)
			}
		}
	}
	db.memtables.DropStudy(studyID)
	if db.ringbuf != nil {
		db.ringbuf.DropStudy(studyID)
	}

	if db.wal != nil {
		if err := db.wal.RemoveStudy(studyID); err != nil {
			db.logger.Error("remove wal failed", "study_id", studyID, "err", err)
			return fmt.Errorf("remove wal: %w", err)
		}
	}

	if err := db.store.DeleteWithIndex(studyID, db.index); err != nil {
		db.logger.Error("delete study failed", "study_id", studyID, "err", err)
		return err
	}
	_ = db.eventIndex.DeleteStudy(studyID)
	db.logger.Info("study deleted", "study_id", studyID)
	auditDetail := map[string]interface{}{
		"sstable_count": sstableCount,
	}
	if sourceHash != "" {
		auditDetail["source_sha256"] = sourceHash
	}
	for k, v := range detail {
		auditDetail[k] = v
	}
	db.auditLog.Log("delete_study", studyID, auditDetail)
	return nil
}

// FindStudies finds studies by attributes
func (db *DB) FindStudies(attrs map[string]string) ([]*common.Study, error) {
	defer common.StartTimer(db.logger, "find_studies", "attrs", attrs)()

	ids := db.index.FindStudies(attrs)
	var studies []*common.Study
	for _, id := range ids {
		study, err := db.store.Get(id)
		if err != nil {
			continue
		}
		studies = append(studies, study)
	}
	return studies, nil
}

// ImportEDF imports an EDF file as a new study. StudyID is assigned by the server.
func (db *DB) ImportEDF(filePath string, attrs common.StudyAttrs) (*common.Study, error) {
	return db.ImportEDFWithSource(filePath, attrs, nil)
}

// ImportEDFWithSource imports an EDF/BDF file and records source provenance.
func (db *DB) ImportEDFWithSource(filePath string, attrs common.StudyAttrs, source *common.SourceFileMetadata) (*common.Study, error) {
	db.opMu.RLock()
	defer db.opMu.RUnlock()

	studyID, err := common.GenerateStudyID()
	if err != nil {
		return nil, fmt.Errorf("generate study ID: %w", err)
	}

	defer common.StartTimer(db.logger, "import_edf", "file_path", filePath, "study_id", studyID)()

	db.logger.Info("importing EDF", "file_path", filePath, "study_id", studyID)
	result, err := db.importer.Import(filePath, studyID, attrs)
	if err != nil {
		if result != nil && !result.Completed && result.LastRecord > 0 && result.SSTablePath != "" {
			study, jobID, saveErr := db.savePartialImportJob(filePath, studyID, attrs, result)
			if saveErr == nil {
				return study, &ImportIncompleteError{Study: study, JobID: jobID, Cause: err}
			}
		}
		db.logger.Error("import EDF failed", "file_path", filePath, "err", err)
		return nil, fmt.Errorf("import edf: %w", err)
	}

	sourceMeta := db.sourceFileMetadata(filePath, source)
	sourceMeta.Format = result.SourceFileFormat

	var dataSize int64
	if fi, statErr := os.Stat(result.SSTablePath); statErr == nil {
		dataSize = fi.Size()
	}

	study := &common.Study{
		StudyID:             studyID,
		Name:                studyID,
		PatientID:           result.PatientID,
		CreatedAt:           time.Now().UTC(),
		Attributes:          attrs,
		Channels:            result.Channels,
		Events:              result.Events,
		DataRecordDurSec:    result.DataRecordDurSec,
		RecordStartTime:     result.StartTime,
		SourceFileFormat:    result.SourceFileFormat,
		SourceFormatWarning: result.SourceFormatWarning,
		SourceFile:          sourceMeta,
		StartIndex:          result.StartIndex,
		EndIndex:            result.EndIndex,
		NumSamples:          result.NumSamples,
		SSTableFiles: []common.SSTableRef{{
			FilePath:   result.SSTablePath,
			IndexRange: common.IndexRange{Start: result.StartIndex, End: result.EndIndex},
			NumBlocks:  result.NumBlocks,
			DataSize:   dataSize,
		}},
	}

	if err := db.createStudy(study); err != nil {
		_ = os.Remove(result.SSTablePath)
		return nil, fmt.Errorf("create study: %w", err)
	}

	// Cache channels so any subsequent auto-flush writes a valid SSTable channel directory.
	if len(study.Channels) > 0 {
		db.memtables.SetStudyChannels(studyID, study.Channels)
	}

	db.logger.Info("EDF import complete",
		"study_id", studyID,
		"channels", result.NumChannels,
		"samples", result.NumSamples,
		"blocks", result.NumBlocks,
		"duration", result.Duration)
	db.auditLog.Log("import_edf", studyID, map[string]interface{}{
		"file":             filePath,
		"source_uri":       sourceMeta.SourceURI,
		"original_name":    sourceMeta.OriginalName,
		"sha256":           sourceMeta.SHA256,
		"size_bytes":       sourceMeta.SizeBytes,
		"imported_by":      sourceMeta.ImportedBy,
		"software_version": sourceMeta.SoftwareVersion,
		"format":           sourceMeta.Format,
		"channels":         result.NumChannels,
		"samples":          result.NumSamples,
	})
	return study, nil
}

func (db *DB) sourceFileMetadata(filePath string, source *common.SourceFileMetadata) *common.SourceFileMetadata {
	meta := &common.SourceFileMetadata{}
	if source != nil {
		*meta = *source
	}
	if meta.StoredPath == "" {
		meta.StoredPath = filePath
	}
	if meta.SourceURI == "" {
		meta.SourceURI = filePath
	}
	if meta.OriginalName == "" {
		meta.OriginalName = filepath.Base(filePath)
	}
	if meta.ImportedAt.IsZero() {
		meta.ImportedAt = time.Now().UTC()
	}
	if meta.SoftwareVersion == "" {
		meta.SoftwareVersion = common.EEGDBVersion
	}
	if fi, err := os.Stat(filePath); err == nil {
		meta.SizeBytes = fi.Size()
		meta.ModifiedAt = fi.ModTime().UTC()
	}
	if meta.SHA256 == "" {
		if sum, err := fileSHA256(filePath); err == nil {
			meta.SHA256 = sum
		}
	}
	return meta
}

func isContiguousIndices(indices []uint64) bool {
	for i := 1; i < len(indices); i++ {
		if indices[i] != indices[i-1]+1 {
			return false
		}
	}
	return true
}

// If sampleIndex is 0, auto-assigns the next available index for this channel.
func (db *DB) WriteSample(studyID string, channelID uint16, sampleIndex uint64, value int16) error {
	db.opMu.RLock()
	defer db.opMu.RUnlock()

	if err := db.validateWriteTarget(studyID, channelID, common.DataTypeADC_RAW_INT16); err != nil {
		return err
	}
	if db.ringbuf != nil {
		if err := db.ringbuf.WriteInt16(studyID, channelID, sampleIndex, []int16{value}); err != nil {
			return err
		}
		db.logger.Debug("sample written", "study_id", studyID, "channel_id", channelID, "sample_index", sampleIndex)
		return nil
	}
	if err := db.memtables.Write(studyID, channelID, sampleIndex, value); err != nil {
		db.logger.Error("write sample failed", "study_id", studyID, "channel_id", channelID, "err", err)
		return err
	}
	db.logger.Debug("sample written", "study_id", studyID, "channel_id", channelID, "sample_index", sampleIndex)
	return nil
}

// WriteSampleBatch writes multiple int16 samples with explicit sample indices.
func (db *DB) WriteSampleBatch(studyID string, channelID uint16, sampleIndices []uint64, values []int16) (int, error) {
	db.opMu.RLock()
	defer db.opMu.RUnlock()

	if len(sampleIndices) != len(values) {
		return 0, fmt.Errorf("sampleIndices and values length mismatch")
	}
	if err := db.validateWriteTarget(studyID, channelID, common.DataTypeADC_RAW_INT16); err != nil {
		return 0, err
	}

	if db.ringbuf != nil && len(sampleIndices) > 0 && isContiguousIndices(sampleIndices) {
		if err := db.ringbuf.WriteInt16(studyID, channelID, sampleIndices[0], values); err != nil {
			return 0, err
		}
		return len(values), nil
	}

	if db.wal != nil {
		if err := db.wal.WriteBatch(studyID, channelID, sampleIndices, values); err != nil {
			db.logger.Error("wal batch write failed", "study_id", studyID, "channel_id", channelID, "err", err)
			return 0, err
		}
	}

	mt := db.memtables.GetMemTable(studyID)
	if err := mt.WriteBatch(channelID, sampleIndices, values); err != nil {
		db.logger.Error("write batch failed", "study_id", studyID, "channel_id", channelID, "err", err)
		return 0, err
	}

	// Batch writes bypass MemTableManager.Write so we trigger the size check here.
	if mt.IsFull() {
		db.logger.Info("memtable full after batch write, triggering flush", "study_id", studyID, "size", mt.Size())
		if err := db.FlushMemTable(studyID); err != nil {
			db.logger.Warn("auto-flush after batch write failed", "study_id", studyID, "err", err)
		}
	}

	db.logger.Debug("batch written", "study_id", studyID, "channel_id", channelID, "count", len(sampleIndices))
	return len(sampleIndices), nil
}

// WriteContinuousBatch writes a contiguous block of samples starting at startIndex.
func (db *DB) WriteContinuousBatch(studyID string, channelID uint16, startIndex uint64, dataType uint8, data interface{}) (int, error) {
	db.opMu.RLock()
	defer db.opMu.RUnlock()

	if err := db.validateWriteTarget(studyID, channelID, dataType); err != nil {
		return 0, err
	}

	// INT16 batch still uses WAL-backed sparse memtable path.
	if dataType == common.DataTypeADC_RAW_INT16 {
		if d, ok := data.([]int16); ok {
			if db.ringbuf != nil {
				return len(d), db.ringbuf.WriteInt16(studyID, channelID, startIndex, d)
			}
			count := len(d)
			sampleIndices := make([]uint64, count)
			for i := 0; i < count; i++ {
				sampleIndices[i] = startIndex + uint64(i)
			}
			if db.wal != nil {
				if err := db.wal.WriteBatch(studyID, channelID, sampleIndices, d); err != nil {
					return 0, err
				}
			}
			mt := db.memtables.GetMemTable(studyID)
			if err := mt.WriteBatch(channelID, sampleIndices, d); err != nil {
				return 0, err
			}
			if mt.IsFull() {
				if err := db.FlushMemTable(studyID); err != nil {
					db.logger.Warn("auto-flush after continuous int16 write failed", "study_id", studyID, "err", err)
				}
			}
			return count, nil
		}
	}

	if db.wal != nil {
		if err := db.wal.WriteTypedBatch(studyID, channelID, startIndex, dataType, data); err != nil {
			return 0, err
		}
	}

	n, err := db.memtables.WriteContinuousBatch(studyID, channelID, startIndex, dataType, data)
	if err != nil {
		return 0, err
	}
	// Accumulate in memtable like INT16 / EDF import; flush on IsFull, FlushStudy, or Close.
	db.logger.Debug("continuous batch written",
		"study_id", studyID,
		"channel_id", channelID,
		"count", n,
		"data_type", dataType)
	return n, nil
}

// QueryChannel reads all samples for a channel from a study's SSTables and memtable
func (db *DB) QueryChannel(studyID string, channelID uint16) ([]int16, error) {
	db.logger.Debug("query channel", "study_id", studyID, "channel_id", channelID)
	study, err := db.store.Get(studyID)
	if err != nil {
		return nil, err
	}

	endIndex := study.EndIndex
	if endIndex == 0 {
		endIndex = ^uint64(0)
	}
	return db.QueryChannelByIndex(studyID, channelID, study.StartIndex, endIndex)
}

// QueryChannelByIndex reads samples for a channel within a sample index range [startIndex, endIndex).
func (db *DB) QueryChannelByIndex(studyID string, channelID uint16, startIndex, endIndex uint64) ([]int16, error) {
	defer common.StartTimer(db.logger, "query_channel_by_index",
		"study_id", studyID,
		"channel_id", channelID,
		"start_index", startIndex,
		"end_index", endIndex)()

	db.logger.Debug("query channel by index",
		"study_id", studyID,
		"channel_id", channelID,
		"start_index", startIndex,
		"end_index", endIndex)
	study, err := db.store.Get(studyID)
	if err != nil {
		return nil, err
	}

	var allSamples []int16

	// Sort SSTable files by their start index so high-water mark de-dup works
	// correctly when a recovery produces overlapping files.
	files := make([]common.SSTableRef, len(study.SSTableFiles))
	copy(files, study.SSTableFiles)
	sortSSTableRefs(files)

	highWater := startIndex
	for _, ref := range files {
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
	mt := db.memtables.GetMemTable(studyID)
	if mt != nil {
		memStart := highWater
		if memStart < startIndex {
			memStart = startIndex
		}
		records := mt.ReadChannelRange(channelID, memStart, endIndex)
		for _, rec := range records {
			allSamples = append(allSamples, rec.Value)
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
func (db *DB) QueryChannelRange(studyID string, channelID uint16, startTime, endTime int64) ([]int16, error) {
	db.logger.Debug("query channel range",
		"study_id", studyID,
		"channel_id", channelID,
		"start_time", startTime,
		"end_time", endTime)
	study, err := db.store.Get(studyID)
	if err != nil {
		return nil, err
	}

	// Convert time range to index range using sample rate
	var sampleRate float64
	for _, ch := range study.Channels {
		if ch.ChannelID == channelID {
			sampleRate = ch.SampleRate
			break
		}
	}
	if sampleRate <= 0 {
		sampleRate = 512
	}
	startIndex := uint64(float64(startTime) * sampleRate / 1e6)
	endIndex := uint64(float64(endTime) * sampleRate / 1e6)

	return db.QueryChannelByIndex(studyID, channelID, startIndex, endIndex)
}

// QueryChannelInt24 reads all int24 samples for a channel.
func (db *DB) QueryChannelInt24(studyID string, channelID uint16) ([]int32, error) {
	study, err := db.store.Get(studyID)
	if err != nil {
		return nil, err
	}
	endIndex := study.EndIndex
	if endIndex == 0 {
		endIndex = ^uint64(0)
	}
	return db.QueryChannelInt24ByIndex(studyID, channelID, study.StartIndex, endIndex)
}

// QueryChannelInt24ByIndex reads int24 samples in sample index range [startIndex, endIndex).
func (db *DB) QueryChannelInt24ByIndex(studyID string, channelID uint16, startIndex, endIndex uint64) ([]int32, error) {
	study, err := db.store.Get(studyID)
	if err != nil {
		return nil, err
	}

	var allSamples []int32
	files := make([]common.SSTableRef, len(study.SSTableFiles))
	copy(files, study.SSTableFiles)
	sortSSTableRefs(files)

	highWater := startIndex
	for _, ref := range files {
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

	mt := db.memtables.GetMemTable(studyID)
	if mt != nil {
		memStart := highWater
		if memStart < startIndex {
			memStart = startIndex
		}
		if typed := mt.ReadTypedInt24Range(channelID, memStart, endIndex); len(typed) > 0 {
			allSamples = append(allSamples, typed...)
		} else {
			// Fallback: sparse int16 memtable widened to int32.
			records := mt.ReadChannelRange(channelID, memStart, endIndex)
			for _, rec := range records {
				allSamples = append(allSamples, int32(rec.Value))
			}
		}
	}
	return allSamples, nil
}

// QueryChannelInt24Range reads int24 samples in a time range (microseconds).
func (db *DB) QueryChannelInt24Range(studyID string, channelID uint16, startTime, endTime int64) ([]int32, error) {
	study, err := db.store.Get(studyID)
	if err != nil {
		return nil, err
	}
	sampleRate := 0.0
	for _, ch := range study.Channels {
		if ch.ChannelID == channelID {
			sampleRate = ch.SampleRate
			break
		}
	}
	if sampleRate <= 0 {
		sampleRate = 512
	}
	startIndex := uint64(float64(startTime) * sampleRate / 1e6)
	endIndex := uint64(float64(endTime) * sampleRate / 1e6)
	return db.QueryChannelInt24ByIndex(studyID, channelID, startIndex, endIndex)
}

// FlushMemTable flushes a study's memtable to SSTable
func (db *DB) FlushMemTable(studyID string) error {
	defer common.StartTimer(db.logger, "flush_memtable", "study_id", studyID)()

	if db.ringbuf != nil {
		if err := db.ringbuf.Flush(studyID); err != nil {
			return fmt.Errorf("ringbuf flush: %w", err)
		}
	}

	db.logger.Info("flushing memtable", "study_id", studyID)
	study, err := db.store.Get(studyID)
	if err != nil {
		return err
	}

	path, err := db.memtables.Flush(studyID, study.Channels, func(studyID string, path string) error {
		return db.onMemTableFlushed(studyID, path)
	})
	if err != nil {
		db.logger.Error("flush memtable failed", "study_id", studyID, "err", err)
		return fmt.Errorf("flush memtable: %w", err)
	}

	if path != "" {
		db.logger.Info("memtable flushed", "study_id", studyID, "path", path)
	} else {
		db.logger.Debug("memtable flush skipped (empty)", "study_id", studyID)
	}

	return nil
}

// ListStudies returns all study IDs
func (db *DB) ListStudies() []string {
	return db.store.List()
}

// DataDir returns the database data directory
func (db *DB) DataDir() string {
	return db.dataDir
}

// Stats returns database statistics
func (db *DB) Stats() map[string]interface{} {
	return map[string]interface{}{
		"studies":       db.store.Count(),
		"index_stats":   db.index.Stats(),
		"storage_stats": db.StorageStats(),
		"data_dir":      db.dataDir,
	}
}

// StorageStats returns lightweight SSTable reference statistics from metadata.
func (db *DB) StorageStats() map[string]interface{} {
	referenced := 0
	tombstoned := 0
	remoteOnly := 0
	var bytes int64
	for _, study := range db.store.GetAll() {
		for _, ref := range study.SSTableFiles {
			if ref.Tombstone {
				tombstoned++
				continue
			}
			referenced++
			bytes += ref.DataSize
			if ref.RemoteKey != "" {
				remoteOnly++
			}
		}
	}
	return map[string]interface{}{
		"referenced_sstables":  referenced,
		"tombstoned_sstables":  tombstoned,
		"remote_only_sstables": remoteOnly,
		"referenced_bytes":     bytes,
	}
}

// MemTableStats returns memtable statistics for all studies
func (db *DB) MemTableStats() map[string]interface{} {
	studyIDs := db.memtables.GetAllStudyIDs()
	sizes := make(map[string]int64)
	for _, id := range studyIDs {
		sizes[id] = db.memtables.GetMemTableSize(id)
	}
	return map[string]interface{}{
		"study_count": len(studyIDs),
		"sizes":       sizes,
	}
}

// GetChannelDataType returns the DataType for a channel in a study.
func (db *DB) GetChannelDataType(studyID string, channelID uint16) (uint8, error) {
	study, err := db.store.Get(studyID)
	if err != nil {
		return 0, err
	}
	for _, ch := range study.Channels {
		if ch.ChannelID == channelID {
			return ch.DataType, nil
		}
	}
	return common.DataTypeADC_RAW_INT16, nil
}

// sortSSTableRefs sorts SSTable refs by their start index in ascending order.
func sortSSTableRefs(refs []common.SSTableRef) {
	for i := 1; i < len(refs); i++ {
		for j := i; j > 0 && refs[j].IndexRange.Start < refs[j-1].IndexRange.Start; j-- {
			refs[j], refs[j-1] = refs[j-1], refs[j]
		}
	}
}
