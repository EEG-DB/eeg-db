package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/sstable"
)

var memtableLogger = common.NewDefaultLogger("memtable")

// MemTableRecord is a single sample in memory
type MemTableRecord struct {
	ChannelID uint16
	Timestamp int64 // microseconds
	Value     int16
}

// MemTable holds in-memory data before flushing to SSTable
type MemTable struct {
	studyID    string
	records    map[uint16][]MemTableRecord // channelID -> sorted records
	mu         sync.RWMutex
	size       int64 // approximate size in bytes
	maxSize    int64
	createdAt  time.Time
	minTime    int64
	maxTime    int64
}

// NewMemTable creates a new MemTable for a study
func NewMemTable(studyID string, maxSize int64) *MemTable {
	memtableLogger.Debugf("creating memtable for study %s (maxSize=%d)", studyID, maxSize)
	return &MemTable{
		studyID:   studyID,
		records:   make(map[uint16][]MemTableRecord),
		maxSize:   maxSize,
		createdAt: time.Now(),
		minTime:   0,
		maxTime:   0,
	}
}

// Write adds a single sample to the memtable
func (mt *MemTable) Write(channelID uint16, timestamp int64, value int16) {
	mt.mu.Lock()
	defer mt.mu.Unlock()

	rec := MemTableRecord{
		ChannelID: channelID,
		Timestamp: timestamp,
		Value:     value,
	}

	mt.records[channelID] = append(mt.records[channelID], rec)
	mt.size += 12 // approx size: 2 + 8 + 2 = 12 bytes

	if mt.minTime == 0 || timestamp < mt.minTime {
		mt.minTime = timestamp
	}
	if timestamp > mt.maxTime {
		mt.maxTime = timestamp
	}
}

// WriteBatch adds multiple samples
func (mt *MemTable) WriteBatch(channelID uint16, timestamps []int64, values []int16) error {
	if len(timestamps) != len(values) {
		return fmt.Errorf("timestamps and values length mismatch")
	}

	mt.mu.Lock()
	defer mt.mu.Unlock()

	for i := range timestamps {
		rec := MemTableRecord{
			ChannelID: channelID,
			Timestamp: timestamps[i],
			Value:     values[i],
		}
		mt.records[channelID] = append(mt.records[channelID], rec)
		mt.size += 12

		if mt.minTime == 0 || timestamps[i] < mt.minTime {
			mt.minTime = timestamps[i]
		}
		if timestamps[i] > mt.maxTime {
			mt.maxTime = timestamps[i]
		}
	}

	return nil
}

// ReadChannel reads all records for a channel
func (mt *MemTable) ReadChannel(channelID uint16) []MemTableRecord {
	mt.mu.RLock()
	defer mt.mu.RUnlock()

	return mt.records[channelID]
}

// ReadChannelRange reads records for a channel in a time range
func (mt *MemTable) ReadChannelRange(channelID uint16, start, end int64) []MemTableRecord {
	mt.mu.RLock()
	defer mt.mu.RUnlock()

	all := mt.records[channelID]
	// Binary search for start
	left := sort.Search(len(all), func(i int) bool {
		return all[i].Timestamp >= start
	})
	// Binary search for end
	right := sort.Search(len(all), func(i int) bool {
		return all[i].Timestamp >= end
	})

	if left >= len(all) || right <= left {
		return nil
	}
	return all[left:right]
}

// Size returns approximate size in bytes
func (mt *MemTable) Size() int64 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return mt.size
}

// IsFull checks if memtable has reached max size
func (mt *MemTable) IsFull() bool {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return mt.size >= mt.maxSize
}

// TimeRange returns the time range of data in memtable
func (mt *MemTable) TimeRange() (int64, int64) {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return mt.minTime, mt.maxTime
}

// Flush writes memtable data to an SSTable file and returns the output path
func (mt *MemTable) Flush(outputPath string, channels []common.ChannelDef, blockDurationMs uint32) (string, error) {
	mt.mu.Lock()
	defer mt.mu.Unlock()

	if len(mt.records) == 0 {
		memtableLogger.Debugf("flush skipped for study %s: empty memtable", mt.studyID)
		return "", fmt.Errorf("empty memtable")
	}

	memtableLogger.Infof("flushing memtable for study %s to %s", mt.studyID, outputPath)
	writer, err := sstable.NewWriter(outputPath, blockDurationMs)
	if err != nil {
		memtableLogger.Errorf("create sstable writer %s failed: %v", outputPath, err)
		return "", fmt.Errorf("create sstable writer: %w", err)
	}

	if err := writer.WriteChannelDirectory(channels); err != nil {
		writer.Close()
		memtableLogger.Errorf("write channel directory failed: %v", err)
		return "", fmt.Errorf("write channel directory: %w", err)
	}

	// Group records by block time window
	blockDurationUs := int64(blockDurationMs) * 1000

	// Collect all timestamps to determine block boundaries
	blockMap := make(map[int64]map[uint16][]MemTableRecord)
	for chID, recs := range mt.records {
		for _, rec := range recs {
			blockStart := (rec.Timestamp / blockDurationUs) * blockDurationUs
			if blockMap[blockStart] == nil {
				blockMap[blockStart] = make(map[uint16][]MemTableRecord)
			}
			blockMap[blockStart][chID] = append(blockMap[blockStart][chID], rec)
		}
	}

	// Sort block starts
	var blockStarts []int64
	for bs := range blockMap {
		blockStarts = append(blockStarts, bs)
	}
	sort.Slice(blockStarts, func(i, j int) bool {
		return blockStarts[i] < blockStarts[j]
	})

	// Write each block
	for _, blockStart := range blockStarts {
		chMap := blockMap[blockStart]
		var chunks []common.ColumnChunk

		// Sort channel IDs for deterministic output
		var chIDs []uint16
		for chID := range chMap {
			chIDs = append(chIDs, chID)
		}
		sort.Slice(chIDs, func(i, j int) bool { return chIDs[i] < chIDs[j] })

		for _, chID := range chIDs {
			recs := chMap[chID]
			// Sort by timestamp within block
			sort.Slice(recs, func(i, j int) bool {
				return recs[i].Timestamp < recs[j].Timestamp
			})

			// Convert to int16 samples
			samples := make([]int16, len(recs))
			for i, rec := range recs {
				samples[i] = rec.Value
			}

			chunks = append(chunks, common.ColumnChunk{
				ChannelID: chID,
				DataType:  common.DataTypeADC_RAW_INT16,
				Samples:   samples,
			})
		}

		if err := writer.WriteBlock(blockStart, chunks); err != nil {
			writer.Close()
			memtableLogger.Errorf("write block at %d failed: %v", blockStart, err)
			return "", fmt.Errorf("write block: %w", err)
		}
	}

	if err := writer.Close(); err != nil {
		memtableLogger.Errorf("close sstable writer failed: %v", err)
		return "", fmt.Errorf("close writer: %w", err)
	}

	memtableLogger.Infof("memtable flushed for study %s: %d blocks -> %s", mt.studyID, writer.BlockCount(), outputPath)
	return outputPath, nil
}

// Clear resets the memtable
func (mt *MemTable) Clear() {
	mt.mu.Lock()
	defer mt.mu.Unlock()

	memtableLogger.Debugf("clearing memtable for study %s", mt.studyID)
	mt.records = make(map[uint16][]MemTableRecord)
	mt.size = 0
	mt.minTime = 0
	mt.maxTime = 0
}

// MemTableFlushFunc is called when a memtable needs to be flushed
type MemTableFlushFunc func(studyID string, path string) error

// MemTableManager manages memtables for multiple studies
type MemTableManager struct {
	mu            sync.RWMutex
	tables        map[string]*MemTable
	wal           *WAL
	flushDir      string
	maxSize       int64
	flushInterval time.Duration
	onFlush       MemTableFlushFunc
	stopCh        chan struct{}
	wg            sync.WaitGroup
}

// NewMemTableManager creates a manager
func NewMemTableManager(wal *WAL, flushDir string, maxSize int64) *MemTableManager {
	return &MemTableManager{
		tables:   make(map[string]*MemTable),
		wal:      wal,
		flushDir: flushDir,
		maxSize:  maxSize,
		stopCh:   make(chan struct{}),
	}
}

// SetFlushInterval sets the automatic flush interval (0 = disabled)
func (mm *MemTableManager) SetFlushInterval(interval time.Duration) {
	mm.mu.Lock()
	defer mm.mu.Unlock()
	mm.flushInterval = interval
}

// SetFlushCallback sets the callback invoked after a successful flush
func (mm *MemTableManager) SetFlushCallback(fn MemTableFlushFunc) {
	mm.mu.Lock()
	defer mm.mu.Unlock()
	mm.onFlush = fn
}

// StartBackgroundFlush starts a background goroutine that periodically flushes memtables
func (mm *MemTableManager) StartBackgroundFlush(interval time.Duration) {
	mm.SetFlushInterval(interval)
	if interval <= 0 {
		memtableLogger.Debug("background flush disabled (interval <= 0)")
		return
	}

	mm.wg.Add(1)
	go func() {
		defer mm.wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		memtableLogger.Infof("background flush started (interval=%v)", interval)
		for {
			select {
			case <-ticker.C:
				mm.flushAll()
			case <-mm.stopCh:
				memtableLogger.Info("background flush stopped")
				return
			}
		}
	}()
}

// StopBackgroundFlush stops the background flush goroutine
func (mm *MemTableManager) StopBackgroundFlush() {
	close(mm.stopCh)
	mm.wg.Wait()
}

// flushAll flushes all non-empty memtables
func (mm *MemTableManager) flushAll() {
	mm.mu.RLock()
	studyIDs := make([]string, 0, len(mm.tables))
	for studyID, mt := range mm.tables {
		if mt.Size() > 0 {
			studyIDs = append(studyIDs, studyID)
		}
	}
	mm.mu.RUnlock()

	for _, studyID := range studyIDs {
		mm.mu.RLock()
		onFlush := mm.onFlush
		mm.mu.RUnlock()

		_, err := mm.Flush(studyID, nil, onFlush)
		if err != nil {
			memtableLogger.Warnf("background flush for study %s failed: %v", studyID, err)
		}
	}
}

// Write routes write to the appropriate memtable
func (mm *MemTableManager) Write(studyID string, channelID uint16, timestamp int64, value int16) error {
	mm.mu.Lock()
	mt, ok := mm.tables[studyID]
	if !ok {
		mt = NewMemTable(studyID, mm.maxSize)
		mm.tables[studyID] = mt
		memtableLogger.Debugf("created new memtable for study %s", studyID)
	}
	mm.mu.Unlock()

	mt.Write(channelID, timestamp, value)

	// Also write to WAL
	if mm.wal != nil {
		if err := mm.wal.Write(studyID, channelID, timestamp, value); err != nil {
			memtableLogger.Errorf("wal write for study %s failed: %v", studyID, err)
			return fmt.Errorf("wal write: %w", err)
		}
	}

	// Auto-flush if memtable is full
	if mt.IsFull() {
		memtableLogger.Infof("memtable for study %s is full (size=%d), triggering auto-flush", studyID, mt.Size())
		mm.mu.RLock()
		onFlush := mm.onFlush
		mm.mu.RUnlock()

		_, err := mm.Flush(studyID, nil, onFlush)
		if err != nil {
			memtableLogger.Errorf("auto-flush for study %s failed: %v", studyID, err)
			// Don't return error here - the write succeeded, flush is best-effort
		}
	}

	return nil
}

// Flush flushes a study's memtable to SSTable
func (mm *MemTableManager) Flush(studyID string, channels []common.ChannelDef, onFlush MemTableFlushFunc) (string, error) {
	mm.mu.Lock()
	mt, ok := mm.tables[studyID]
	mm.mu.Unlock()

	if !ok || mt.Size() == 0 {
		memtableLogger.Debugf("flush skipped for study %s: no memtable or empty", studyID)
		return "", nil
	}

	outputPath := filepath.Join(mm.flushDir, fmt.Sprintf("%s_%d.eegs", studyID, time.Now().UnixMilli()))
	if err := os.MkdirAll(mm.flushDir, 0755); err != nil {
		memtableLogger.Errorf("create flush dir %s failed: %v", mm.flushDir, err)
		return "", fmt.Errorf("create flush dir: %w", err)
	}

	_, err := mt.Flush(outputPath, channels, common.DefaultBlockDurationMs)
	if err != nil {
		memtableLogger.Errorf("flush memtable for study %s failed: %v", studyID, err)
		return "", err
	}

	// Clear memtable after successful flush
	mt.Clear()

	// Sync WAL
	if mm.wal != nil {
		if err := mm.wal.Sync(studyID); err != nil {
			memtableLogger.Warnf("wal sync for study %s failed: %v", studyID, err)
		}
	}

	// Invoke callback if set
	if onFlush != nil {
		if err := onFlush(studyID, outputPath); err != nil {
			memtableLogger.Warnf("flush callback for study %s failed: %v", studyID, err)
		}
	}

	memtableLogger.Infof("memtable flushed for study %s -> %s", studyID, outputPath)
	return outputPath, nil
}

// Recover replays WAL records into memtables
func (mm *MemTableManager) Recover(studyID string, channels []common.ChannelDef) error {
	if mm.wal == nil {
		return nil
	}

	records, err := mm.wal.Recover(studyID)
	if err != nil {
		return fmt.Errorf("wal recover for study %s: %w", studyID, err)
	}

	if len(records) == 0 {
		memtableLogger.Debugf("no WAL records to recover for study %s", studyID)
		return nil
	}

	mm.mu.Lock()
	mt, ok := mm.tables[studyID]
	if !ok {
		mt = NewMemTable(studyID, mm.maxSize)
		mm.tables[studyID] = mt
	}
	mm.mu.Unlock()

	for _, rec := range records {
		mt.Write(rec.ChannelID, rec.Timestamp, rec.Value)
	}

	memtableLogger.Infof("recovered %d WAL records into memtable for study %s", len(records), studyID)

	// After recovery, auto-flush if memtable is full
	if mt.IsFull() {
		memtableLogger.Infof("recovered memtable for study %s is full, triggering auto-flush", studyID)
		mm.mu.RLock()
		onFlush := mm.onFlush
		mm.mu.RUnlock()

		_, err := mm.Flush(studyID, channels, onFlush)
		if err != nil {
			memtableLogger.Errorf("auto-flush after recovery for study %s failed: %v", studyID, err)
		}
	}

	return nil
}

// GetMemTable returns a study's memtable (creating if needed)
func (mm *MemTableManager) GetMemTable(studyID string) *MemTable {
	mm.mu.Lock()
	defer mm.mu.Unlock()

	mt, ok := mm.tables[studyID]
	if !ok {
		mt = NewMemTable(studyID, mm.maxSize)
		mm.tables[studyID] = mt
	}
	return mt
}

// GetAllStudyIDs returns all study IDs with memtables
func (mm *MemTableManager) GetAllStudyIDs() []string {
	mm.mu.RLock()
	defer mm.mu.RUnlock()

	ids := make([]string, 0, len(mm.tables))
	for id := range mm.tables {
		ids = append(ids, id)
	}
	return ids
}

// GetMemTableSize returns the size of a study's memtable
func (mm *MemTableManager) GetMemTableSize(studyID string) int64 {
	mm.mu.RLock()
	mt, ok := mm.tables[studyID]
	mm.mu.RUnlock()

	if !ok {
		return 0
	}
	return mt.Size()
}
