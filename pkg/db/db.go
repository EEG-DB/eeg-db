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

// DB is the top-level database handle
type DB struct {
	dataDir   string
	store     *meta.Store
	index     *meta.Index
	wal       *engine.WAL
	memtables *engine.MemTableManager
	importer  *ingest.EDFImporter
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
	}

	return db, nil
}

// Close closes the database
func (db *DB) Close() error {
	if db.wal != nil {
		db.wal.Close()
	}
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
		return fmt.Errorf("store study: %w", err)
	}

	db.index.IndexStudy(study)
	return nil
}

// GetStudy retrieves a study by ID
func (db *DB) GetStudy(studyID string) (*common.Study, error) {
	return db.store.Get(studyID)
}

// UpdateStudy updates a study
func (db *DB) UpdateStudy(study *common.Study) error {
	if err := db.store.Update(study); err != nil {
		return err
	}
	db.index.IndexStudy(study)
	return nil
}

// DeleteStudy deletes a study
func (db *DB) DeleteStudy(studyID string) error {
	if err := db.store.Delete(studyID); err != nil {
		return err
	}
	db.index.RemoveStudy(studyID)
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
	result, err := db.importer.Import(filePath, studyID, attrs)
	if err != nil {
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

	return study, nil
}

// WriteSample writes a single sample (real-time path)
func (db *DB) WriteSample(studyID string, channelID uint16, timestamp int64, value int16) error {
	return db.memtables.Write(studyID, channelID, timestamp, value)
}

// QueryChannel reads all samples for a channel from a study's SSTables
func (db *DB) QueryChannel(studyID string, channelID uint16) ([]int16, error) {
	study, err := db.store.Get(studyID)
	if err != nil {
		return nil, err
	}

	var allSamples []int16

	// Read from SSTables
	for _, ref := range study.SSTableFiles {
		reader, err := sstable.NewReader(ref.FilePath)
		if err != nil {
			continue
		}
		samples, err := reader.ReadChannel(channelID)
		reader.Close()
		if err != nil {
			continue
		}
		allSamples = append(allSamples, samples...)
	}

	return allSamples, nil
}

// QueryChannelRange reads samples for a channel within a time range (P0 core query)
func (db *DB) QueryChannelRange(studyID string, channelID uint16, startTime, endTime int64) ([]int16, error) {
	study, err := db.store.Get(studyID)
	if err != nil {
		return nil, err
	}

	var allSamples []int16

	for _, ref := range study.SSTableFiles {
		reader, err := sstable.NewReader(ref.FilePath)
		if err != nil {
			continue
		}
		samples, err := reader.ReadChannelRange(channelID, startTime, endTime)
		reader.Close()
		if err != nil {
			continue
		}
		allSamples = append(allSamples, samples...)
	}

	return allSamples, nil
}

// FlushMemTable flushes a study's memtable to SSTable
func (db *DB) FlushMemTable(studyID string) error {
	study, err := db.store.Get(studyID)
	if err != nil {
		return err
	}

	path, err := db.memtables.Flush(studyID, study.Channels)
	if err != nil {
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
	}

	return nil
}

// ListStudies returns all study IDs
func (db *DB) ListStudies() []string {
	return db.store.List()
}

// Stats returns database statistics
func (db *DB) Stats() map[string]interface{} {
	return map[string]interface{}{
		"studies":     db.store.Count(),
		"index_stats": db.index.Stats(),
		"data_dir":    db.dataDir,
	}
}
