package db

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/engine"
	"github.com/eegdb/eegdb/pkg/ingest"
	"github.com/eegdb/eegdb/pkg/meta"
	"github.com/eegdb/eegdb/pkg/sstable"
)

var logger = common.NewDefaultLogger("db")

// DB is the top-level database handle
type DB struct {
	dataDir   string
	store     *meta.Store
	index     *meta.Index
	wal       *engine.WAL
	memtables *engine.MemTableManager
	importer  *ingest.EDFImporter
	logger    *common.Logger
}

// Options configures the database
type Options struct {
	DataDir         string
	MemTableSize    int64  // max memtable size in bytes
	BlockDurationMs uint32 // block duration in milliseconds
}

// DefaultOptions returns sensible defaults
func DefaultOptions() Options {
	return Options{
		DataDir:         "./data",
		MemTableSize:    64 * 1024 * 1024, // 64MB
		BlockDurationMs: common.DefaultBlockDurationMs,
	}
}

// Open opens or creates a database at the given path
func Open(opts Options) (*DB, error) {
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

	index := meta.NewIndex()
	index.Rebuild(store.GetAll())

	wal, err := engine.NewWAL(walDir)
	if err != nil {
		return nil, fmt.Errorf("open wal: %w", err)
	}

	db := &DB{
		dataDir:   opts.DataDir,
		store:     store,
		index:     index,
		wal:       wal,
		memtables: engine.NewMemTableManager(wal, sstableDir, opts.MemTableSize),
		importer:  ingest.NewEDFImporter(sstableDir),
		logger:    logger,
	}

	db.logger.Infof("database opened at %s", opts.DataDir)
	db.logger.Debugf("memtable_size=%d, block_duration_ms=%d", opts.MemTableSize, opts.BlockDurationMs)
	return db, nil
}

// Close closes the database
func (db *DB) Close() error {
	db.logger.Info("closing database")
	if db.wal != nil {
		if err := db.wal.Close(); err != nil {
			db.logger.Warnf("wal close error: %v", err)
		}
	}
	db.logger.Info("database closed")
	return nil
}

// CreateStudy creates a new study
func (db *DB) CreateStudy(study *common.Study) error {
	if study.StudyID == "" {
		return fmt.Errorf("study ID is required")
	}
	if study.CreatedAt.IsZero() {
		study.CreatedAt = time.Now().UTC()
	}

	if err := db.store.Create(study); err != nil {
		db.logger.Errorf("create study %s failed: %v", study.StudyID, err)
		return fmt.Errorf("store study: %w", err)
	}

	db.index.IndexStudy(study)
	db.logger.Infof("study created: %s", study.StudyID)
	return nil
}

// GetStudy retrieves a study by ID
func (db *DB) GetStudy(studyID string) (*common.Study, error) {
	study, err := db.store.Get(studyID)
	if err != nil {
		db.logger.Warnf("get study %s failed: %v", studyID, err)
		return nil, err
	}
	db.logger.Debugf("study retrieved: %s", studyID)
	return study, nil
}

// UpdateStudy updates a study
func (db *DB) UpdateStudy(study *common.Study) error {
	if err := db.store.Update(study); err != nil {
		db.logger.Errorf("update study %s failed: %v", study.StudyID, err)
		return err
	}
	db.index.IndexStudy(study)
	db.logger.Infof("study updated: %s", study.StudyID)
	return nil
}

// DeleteStudy deletes a study
func (db *DB) DeleteStudy(studyID string) error {
	if err := db.store.Delete(studyID); err != nil {
		db.logger.Errorf("delete study %s failed: %v", studyID, err)
		return err
	}
	db.index.RemoveStudy(studyID)
	db.logger.Infof("study deleted: %s", studyID)
	return nil
}

// FindStudies finds studies by attributes
func (db *DB) FindStudies(attrs map[string]string) ([]*common.Study, error) {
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

// ImportEDF imports an EDF file as a study
func (db *DB) ImportEDF(filePath string, studyID string, attrs common.StudyAttrs) (*common.Study, error) {
	db.logger.Infof("importing EDF: %s -> study %s", filePath, studyID)
	result, err := db.importer.Import(filePath, studyID, attrs)
	if err != nil {
		db.logger.Errorf("import EDF %s failed: %v", filePath, err)
		return nil, fmt.Errorf("import edf: %w", err)
	}

	study := &common.Study{
		StudyID:    studyID,
		Name:       studyID,
		CreatedAt:  time.Now().UTC(),
		Attributes: attrs,
		Channels:   result.Channels,
		SSTableFiles: []common.SSTableRef{{
			FilePath:  result.SSTablePath,
			NumBlocks: result.NumBlocks,
		}},
	}

	if err := db.CreateStudy(study); err != nil {
		return nil, fmt.Errorf("create study: %w", err)
	}

	db.logger.Infof("EDF import complete: %s (channels=%d, samples=%d, blocks=%d, duration=%s)",
		studyID, result.NumChannels, result.NumSamples, result.NumBlocks, result.Duration)
	return study, nil
}

// WriteSample writes a single sample (real-time path)
func (db *DB) WriteSample(studyID string, channelID uint16, timestamp int64, value int16) error {
	if err := db.memtables.Write(studyID, channelID, timestamp, value); err != nil {
		db.logger.Errorf("write sample failed (study=%s, ch=%d): %v", studyID, channelID, err)
		return err
	}
	db.logger.Debugf("sample written: study=%s channel=%d ts=%d", studyID, channelID, timestamp)
	return nil
}

// QueryChannel reads all samples for a channel from a study's SSTables
func (db *DB) QueryChannel(studyID string, channelID uint16) ([]int16, error) {
	db.logger.Debugf("query channel: study=%s channel=%d", studyID, channelID)
	study, err := db.store.Get(studyID)
	if err != nil {
		return nil, err
	}

	var allSamples []int16

	// Read from SSTables
	for _, ref := range study.SSTableFiles {
		reader, err := sstable.NewReader(ref.FilePath)
		if err != nil {
			db.logger.Warnf("open sstable %s failed: %v", ref.FilePath, err)
			continue
		}
		samples, err := reader.ReadChannel(channelID)
		reader.Close()
		if err != nil {
			db.logger.Warnf("read channel %d from %s failed: %v", channelID, ref.FilePath, err)
			continue
		}
		allSamples = append(allSamples, samples...)
	}

	db.logger.Debugf("query channel complete: study=%s channel=%d samples=%d", studyID, channelID, len(allSamples))
	return allSamples, nil
}

// QueryChannelRange reads samples for a channel within a time range (P0 core query)
func (db *DB) QueryChannelRange(studyID string, channelID uint16, startTime, endTime int64) ([]int16, error) {
	db.logger.Debugf("query channel range: study=%s channel=%d start=%d end=%d", studyID, channelID, startTime, endTime)
	study, err := db.store.Get(studyID)
	if err != nil {
		return nil, err
	}

	var allSamples []int16

	for _, ref := range study.SSTableFiles {
		reader, err := sstable.NewReader(ref.FilePath)
		if err != nil {
			db.logger.Warnf("open sstable %s failed: %v", ref.FilePath, err)
			continue
		}
		samples, err := reader.ReadChannelRange(channelID, startTime, endTime)
		reader.Close()
		if err != nil {
			db.logger.Warnf("read channel range %d from %s failed: %v", channelID, ref.FilePath, err)
			continue
		}
		allSamples = append(allSamples, samples...)
	}

	db.logger.Debugf("query channel range complete: study=%s channel=%d samples=%d", studyID, channelID, len(allSamples))
	return allSamples, nil
}

// FlushMemTable flushes a study's memtable to SSTable
func (db *DB) FlushMemTable(studyID string) error {
	db.logger.Infof("flushing memtable for study %s", studyID)
	study, err := db.store.Get(studyID)
	if err != nil {
		return err
	}

	path, err := db.memtables.Flush(studyID, study.Channels)
	if err != nil {
		db.logger.Errorf("flush memtable for study %s failed: %v", studyID, err)
		return fmt.Errorf("flush memtable: %w", err)
	}

	if path != "" {
		// Update study with new SSTable reference
		study.SSTableFiles = append(study.SSTableFiles, common.SSTableRef{
			FilePath: path,
		})
		if err := db.store.Update(study); err != nil {
			return fmt.Errorf("update study: %w", err)
		}
		db.logger.Infof("memtable flushed for study %s -> %s", studyID, path)
	} else {
		db.logger.Debugf("memtable flush skipped for study %s (empty)", studyID)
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
		"studies":     db.store.Count(),
		"index_stats": db.index.Stats(),
		"data_dir":    db.dataDir,
	}
}
