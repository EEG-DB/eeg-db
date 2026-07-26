package engine

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/logging"
	"github.com/eegdb/eegdb/pkg/sstable"
	"github.com/eegdb/eegdb/pkg/sstable/blockseg"
)

var memtableLogger = logging.L("memtable")

// MemTableRecord is a single sample in memory.
// Uses SampleIndex (per-channel, 0-based) instead of Timestamp for positioning.
type MemTableRecord struct {
	ChannelID   uint16
	SampleIndex uint64 // per-channel sample index (0-based)
	Value       int16
}

// MemTable holds in-memory data before flushing to SSTable
type MemTable struct {
	studyID   string
	records   map[uint16][]MemTableRecord // channelID -> sorted records
	typed     map[uint16]*TypedChannelBuffer
	mu        sync.RWMutex
	size      int64 // approximate size in bytes
	maxSize   int64
	createdAt time.Time
	minIndex  uint64
	maxIndex  uint64
	nextIndex map[uint16]uint64 // channelID -> next expected sample index
}

// NewMemTable creates a new MemTable for a study
func NewMemTable(studyID string, maxSize int64) *MemTable {
	memtableLogger.Debug("creating memtable", "study_id", studyID, "max_size", maxSize)
	return &MemTable{
		studyID:   studyID,
		records:   make(map[uint16][]MemTableRecord),
		typed:     make(map[uint16]*TypedChannelBuffer),
		maxSize:   maxSize,
		createdAt: time.Now(),
		minIndex:  0,
		maxIndex:  0,
		nextIndex: make(map[uint16]uint64),
	}
}

// Write adds a single sample to the memtable.
// If sampleIndex is 0, it auto-assigns the next available index for this channel.
func (mt *MemTable) Write(channelID uint16, sampleIndex uint64, value int16) {
	mt.mu.Lock()
	defer mt.mu.Unlock()

	if sampleIndex == 0 {
		sampleIndex = mt.nextIndex[channelID]
	}
	mt.nextIndex[channelID] = sampleIndex + 1

	rec := MemTableRecord{
		ChannelID:   channelID,
		SampleIndex: sampleIndex,
		Value:       value,
	}

	mt.records[channelID] = append(mt.records[channelID], rec)
	mt.size += 14 // approx size: 2 + 8 + 4 = 14 bytes (was 12 with int64 timestamp)

	if mt.minIndex == 0 || sampleIndex < mt.minIndex {
		mt.minIndex = sampleIndex
	}
	if sampleIndex > mt.maxIndex {
		mt.maxIndex = sampleIndex
	}
}

// ResolveSampleIndex returns the index that Write will use for a sample. It is
// used to put the same index into WAL before mutating the memtable.
func (mt *MemTable) ResolveSampleIndex(channelID uint16, sampleIndex uint64) uint64 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	if sampleIndex == 0 {
		return mt.nextIndex[channelID]
	}
	return sampleIndex
}

// WriteBatch adds multiple samples with explicit indices.
func (mt *MemTable) WriteBatch(channelID uint16, sampleIndices []uint64, values []int16) error {
	if len(sampleIndices) != len(values) {
		return fmt.Errorf("sampleIndices and values length mismatch")
	}

	mt.mu.Lock()
	defer mt.mu.Unlock()

	for i := range sampleIndices {
		rec := MemTableRecord{
			ChannelID:   channelID,
			SampleIndex: sampleIndices[i],
			Value:       values[i],
		}
		mt.records[channelID] = append(mt.records[channelID], rec)
		mt.size += 14

		if mt.minIndex == 0 || sampleIndices[i] < mt.minIndex {
			mt.minIndex = sampleIndices[i]
		}
		if sampleIndices[i] > mt.maxIndex {
			mt.maxIndex = sampleIndices[i]
		}
	}

	// Update nextIndex
	if len(sampleIndices) > 0 {
		lastIdx := sampleIndices[len(sampleIndices)-1]
		if lastIdx+1 > mt.nextIndex[channelID] {
			mt.nextIndex[channelID] = lastIdx + 1
		}
	}

	return nil
}

// WriteTypedContinuous appends a contiguous typed batch (float32 etc.).
func (mt *MemTable) WriteTypedContinuous(channelID uint16, startIndex uint64, dataType uint8, data interface{}) error {
	mt.mu.Lock()
	defer mt.mu.Unlock()

	tb, ok := mt.typed[channelID]
	if !ok {
		tb = &TypedChannelBuffer{}
		mt.typed[channelID] = tb
	}
	before := tb.count()
	if err := tb.WriteContinuous(startIndex, dataType, data); err != nil {
		return err
	}
	added := tb.count() - before
	switch dataType {
	case domain.DataTypeFLOAT32, domain.DataTypeADC_RAW_INT24:
		mt.size += int64(added * 4)
	case domain.DataTypeFLOAT64, domain.DataTypeINT64:
		mt.size += int64(added * 8)
	case domain.DataTypeADC_RAW_INT16:
		mt.size += int64(added * 2)
	}
	last := startIndex + uint64(added) - 1
	if last > mt.maxIndex {
		mt.maxIndex = last
	}
	if mt.minIndex == 0 || startIndex < mt.minIndex {
		mt.minIndex = startIndex
	}
	if added > 0 && startIndex+uint64(added) > mt.nextIndex[channelID] {
		mt.nextIndex[channelID] = startIndex + uint64(added)
	}
	return nil
}

// ReadTypedFloat32Range reads float32 from in-memory typed buffer.
func (mt *MemTable) ReadTypedFloat32Range(channelID uint16, startIndex, endIndex uint64) []float32 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	tb := mt.typed[channelID]
	if tb == nil {
		return nil
	}
	return tb.ReadFloat32ByIndex(startIndex, endIndex)
}

// ReadTypedInt24Range reads int24 from in-memory typed buffer.
func (mt *MemTable) ReadTypedInt24Range(channelID uint16, startIndex, endIndex uint64) []int32 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	tb := mt.typed[channelID]
	if tb == nil {
		return nil
	}
	return tb.ReadInt24ByIndex(startIndex, endIndex)
}

// ReadTypedFloat64Range reads float64 from in-memory typed buffer.
func (mt *MemTable) ReadTypedFloat64Range(channelID uint16, startIndex, endIndex uint64) []float64 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	tb := mt.typed[channelID]
	if tb == nil {
		return nil
	}
	return tb.ReadFloat64ByIndex(startIndex, endIndex)
}

// ReadTypedInt64Range reads int64 from in-memory typed buffer.
func (mt *MemTable) ReadTypedInt64Range(channelID uint16, startIndex, endIndex uint64) []int64 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	tb := mt.typed[channelID]
	if tb == nil {
		return nil
	}
	return tb.ReadInt64ByIndex(startIndex, endIndex)
}

// ReadChannel reads all records for a channel
func (mt *MemTable) ReadChannel(channelID uint16) []MemTableRecord {
	mt.mu.RLock()
	defer mt.mu.RUnlock()

	return mt.records[channelID]
}

// ReadChannelRange reads records for a channel in a sample index range [start, end).
func (mt *MemTable) ReadChannelRange(channelID uint16, start, end uint64) []MemTableRecord {
	mt.mu.RLock()
	defer mt.mu.RUnlock()

	all := mt.records[channelID]
	// Binary search for start
	left := sort.Search(len(all), func(i int) bool {
		return all[i].SampleIndex >= start
	})
	// Binary search for end
	right := sort.Search(len(all), func(i int) bool {
		return all[i].SampleIndex >= end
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
	var extra int64
	for _, tb := range mt.typed {
		extra += tb.approxBytes()
	}
	return mt.size + extra
}

// RecordCount returns the total number of samples currently held in memory.
func (mt *MemTable) RecordCount() int64 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	var count int64
	for _, records := range mt.records {
		count += int64(len(records))
	}
	for _, typed := range mt.typed {
		count += int64(typed.count())
	}
	return count
}

// IsFull checks if memtable has reached max size
func (mt *MemTable) IsFull() bool {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return mt.size >= mt.maxSize
}

// IndexRange returns the sample index range of data in memtable
func (mt *MemTable) IndexRange() (uint64, uint64) {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return mt.minIndex, mt.maxIndex
}

// NextIndex returns the next expected sample index for a channel
func (mt *MemTable) NextIndex(channelID uint16) uint64 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return mt.nextIndex[channelID]
}

// Flush writes memtable data to an SSTable file and returns the output path.
// Data is grouped by fixed-size index blocks (e.g., every N samples per block).
func (mt *MemTable) Flush(outputPath string, channels []domain.ChannelDef, blockDurationMs uint32, blockCodec eegcodec.BlockCodec, lossyCodec eegcodec.LossyCodec, lossyParams eegcodec.LossyParams) (string, error) {
	defer logging.StartTimer(memtableLogger, "flush", "study_id", mt.studyID, "output_path", outputPath)()
	mt.mu.Lock()
	defer mt.mu.Unlock()

	if len(mt.records) == 0 && len(mt.typed) == 0 {
		memtableLogger.Debug("flush skipped: empty memtable", "study_id", mt.studyID)
		return "", fmt.Errorf("empty memtable")
	}

	memtableLogger.Info("flushing memtable", "study_id", mt.studyID, "output_path", outputPath)
	writer, err := sstable.NewWriterWithCodecLossyParams(outputPath, blockDurationMs, blockCodec, lossyCodec, lossyParams)
	if err != nil {
		memtableLogger.Error("create sstable writer failed", "output_path", outputPath, "err", err)
		return "", fmt.Errorf("create sstable writer: %w", err)
	}

	if err := writer.WriteChannelDirectory(channels); err != nil {
		writer.Close()
		memtableLogger.Error("write channel directory failed", "err", err)
		return "", fmt.Errorf("write channel directory: %w", err)
	}

	maxSamplesByChannel := make(map[uint16]uint64, len(channels))
	for _, ch := range channels {
		rate := ch.SampleRate
		if rate <= 0 {
			rate = 512
		}
		maxSamplesByChannel[ch.ChannelID] = blockseg.MaxSamples(blockDurationMs, rate)
	}
	defaultMaxSamples := blockseg.MaxSamples(blockDurationMs, 512)

	chunkMap := make(map[uint64][]domain.ColumnChunk)
	for chID, recs := range mt.records {
		maxSamples := maxSamplesByChannel[chID]
		if maxSamples == 0 {
			maxSamples = defaultMaxSamples
		}
		sort.Slice(recs, func(i, j int) bool { return recs[i].SampleIndex < recs[j].SampleIndex })
		indices := make([]uint64, len(recs))
		for i, rec := range recs {
			indices[i] = rec.SampleIndex
		}
		for _, sp := range blockseg.SpansFromIndices(indices, maxSamples) {
			samples := make([]int16, sp.Count)
			for _, rec := range recs {
				if rec.SampleIndex < sp.Start || rec.SampleIndex >= sp.Start+sp.Count {
					continue
				}
				samples[rec.SampleIndex-sp.Start] = rec.Value
			}
			chunkMap[sp.Start] = append(chunkMap[sp.Start], domain.ColumnChunk{
				ChannelID:  chID,
				DataType:   domain.DataTypeADC_RAW_INT16,
				Samples:    samples,
				StartIndex: sp.Start,
			})
		}
	}

	for chID, tb := range mt.typed {
		maxSamples := maxSamplesByChannel[chID]
		if maxSamples == 0 {
			maxSamples = defaultMaxSamples
		}
		switch tb.DataType {
		case domain.DataTypeFLOAT32:
			for _, sp := range blockseg.SpansFromRange(tb.StartIndex, len(tb.Float32), maxSamples) {
				off := int(sp.Start - tb.StartIndex)
				chunkMap[sp.Start] = append(chunkMap[sp.Start], domain.ColumnChunk{
					ChannelID:  chID,
					DataType:   domain.DataTypeFLOAT32,
					Float32:    append([]float32(nil), tb.Float32[off:off+int(sp.Count)]...),
					StartIndex: sp.Start,
				})
			}
		case domain.DataTypeADC_RAW_INT16:
			for _, sp := range blockseg.SpansFromRange(tb.StartIndex, len(tb.Int16), maxSamples) {
				off := int(sp.Start - tb.StartIndex)
				chunkMap[sp.Start] = append(chunkMap[sp.Start], domain.ColumnChunk{
					ChannelID:  chID,
					DataType:   domain.DataTypeADC_RAW_INT16,
					Samples:    append([]int16(nil), tb.Int16[off:off+int(sp.Count)]...),
					StartIndex: sp.Start,
				})
			}
		case domain.DataTypeADC_RAW_INT24:
			for _, sp := range blockseg.SpansFromRange(tb.StartIndex, len(tb.Int24), maxSamples) {
				off := int(sp.Start - tb.StartIndex)
				chunkMap[sp.Start] = append(chunkMap[sp.Start], domain.ColumnChunk{
					ChannelID:  chID,
					DataType:   domain.DataTypeADC_RAW_INT24,
					Samples24:  append([]int32(nil), tb.Int24[off:off+int(sp.Count)]...),
					StartIndex: sp.Start,
				})
			}
		case domain.DataTypeFLOAT64:
			for _, sp := range blockseg.SpansFromRange(tb.StartIndex, len(tb.Float64), maxSamples) {
				off := int(sp.Start - tb.StartIndex)
				chunkMap[sp.Start] = append(chunkMap[sp.Start], domain.ColumnChunk{
					ChannelID:  chID,
					DataType:   domain.DataTypeFLOAT64,
					Float64:    append([]float64(nil), tb.Float64[off:off+int(sp.Count)]...),
					StartIndex: sp.Start,
				})
			}
		case domain.DataTypeINT64:
			for _, sp := range blockseg.SpansFromRange(tb.StartIndex, len(tb.Int64), maxSamples) {
				off := int(sp.Start - tb.StartIndex)
				chunkMap[sp.Start] = append(chunkMap[sp.Start], domain.ColumnChunk{
					ChannelID:  chID,
					DataType:   domain.DataTypeINT64,
					Int64:      append([]int64(nil), tb.Int64[off:off+int(sp.Count)]...),
					StartIndex: sp.Start,
				})
			}
		default:
			chunkMap[tb.StartIndex] = append(chunkMap[tb.StartIndex], tb.toColumnChunk(chID))
		}
	}

	var blockStarts []uint64
	for bs := range chunkMap {
		blockStarts = append(blockStarts, bs)
	}
	sort.Slice(blockStarts, func(i, j int) bool { return blockStarts[i] < blockStarts[j] })

	for _, blockStart := range blockStarts {
		chunks := chunkMap[blockStart]
		sort.Slice(chunks, func(i, j int) bool { return chunks[i].ChannelID < chunks[j].ChannelID })
		if err := writer.WriteBlock(int64(blockStart), chunks); err != nil {
			writer.Close()
			memtableLogger.Error("write block failed", "block_start", blockStart, "err", err)
			return "", fmt.Errorf("write block: %w", err)
		}
	}

	if err := writer.Close(); err != nil {
		memtableLogger.Error("close sstable writer failed", "err", err)
		return "", fmt.Errorf("close writer: %w", err)
	}

	memtableLogger.Info("memtable flushed", "study_id", mt.studyID, "blocks", writer.BlockCount(), "output_path", outputPath)
	return outputPath, nil
}

// Clear resets the memtable
func (mt *MemTable) Clear() {
	mt.mu.Lock()
	defer mt.mu.Unlock()

	memtableLogger.Debug("clearing memtable", "study_id", mt.studyID)
	mt.records = make(map[uint16][]MemTableRecord)
	mt.typed = make(map[uint16]*TypedChannelBuffer)
	mt.size = 0
	mt.minIndex = 0
	mt.maxIndex = 0
	// Note: nextIndex is preserved across flushes to maintain continuity
}

// MemTableFlushFunc is called when a memtable needs to be flushed
type MemTableFlushFunc func(studyID string, path string) error

// MemTableManager manages memtables for multiple studies
type MemTableManager struct {
	mu              sync.RWMutex
	tables          map[string]*MemTable
	studyChannels   map[string][]domain.ChannelDef // cached channel defs per study
	wal             *WAL
	flushDir        string
	maxSize         int64
	blockDurationMs uint32
	blockCodec      eegcodec.BlockCodec
	lossyCodec      eegcodec.LossyCodec
	lossyParams     eegcodec.LossyParams
	flushInterval   time.Duration
	onFlush         MemTableFlushFunc
	stopCh          chan struct{}
	stopOnce        sync.Once
	wg              sync.WaitGroup
}

// NewMemTableManager creates a manager. blockDurationMs 0 uses domain.DefaultImportBlockDurationMs.
func NewMemTableManager(wal *WAL, flushDir string, maxSize int64, blockDurationMs uint32, blockCodec eegcodec.BlockCodec, lossyCodec eegcodec.LossyCodec, lossyParams eegcodec.LossyParams) *MemTableManager {
	if blockDurationMs == 0 {
		blockDurationMs = domain.DefaultImportBlockDurationMs
	}
	if !eegcodec.ValidBlockCodec(blockCodec) {
		blockCodec = eegcodec.BlockCodecBest
	}
	if lossyParams == (eegcodec.LossyParams{}) {
		lossyParams = eegcodec.DefaultLossyParams()
	}
	return &MemTableManager{
		tables:          make(map[string]*MemTable),
		studyChannels:   make(map[string][]domain.ChannelDef),
		wal:             wal,
		flushDir:        flushDir,
		maxSize:         maxSize,
		blockDurationMs: blockDurationMs,
		blockCodec:      blockCodec,
		lossyCodec:      lossyCodec,
		lossyParams:     lossyParams,
		stopCh:          make(chan struct{}),
	}
}

// SetStudyChannels caches channel definitions so auto-flush can write a valid
// SSTable channel directory without a round-trip to the meta store.
func (mm *MemTableManager) SetStudyChannels(studyID string, channels []domain.ChannelDef) {
	mm.mu.Lock()
	defer mm.mu.Unlock()
	mm.studyChannels[studyID] = channels
}

// DropStudy removes in-memory state for a deleted study (does not touch WAL files).
func (mm *MemTableManager) DropStudy(studyID string) {
	mm.mu.Lock()
	defer mm.mu.Unlock()
	delete(mm.tables, studyID)
	delete(mm.studyChannels, studyID)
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

		memtableLogger.Info("background flush started", "interval", interval)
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

// StopBackgroundFlush stops the background flush goroutine. Safe to call multiple times.
func (mm *MemTableManager) StopBackgroundFlush() {
	mm.stopOnce.Do(func() { close(mm.stopCh) })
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
			memtableLogger.Warn("background flush failed", "study_id", studyID, "err", err)
		}
	}
}

// Write routes write to the appropriate memtable.
// If sampleIndex is 0, auto-assigns next available index.
func (mm *MemTableManager) Write(studyID string, channelID uint16, sampleIndex uint64, value int16) error {
	mm.mu.Lock()
	mt, ok := mm.tables[studyID]
	if !ok {
		mt = NewMemTable(studyID, mm.maxSize)
		mm.tables[studyID] = mt
		memtableLogger.Debug("created new memtable", "study_id", studyID)
	}
	mm.mu.Unlock()

	resolvedIndex := mt.ResolveSampleIndex(channelID, sampleIndex)

	// Write WAL before mutating the memtable so a crash cannot leave an
	// acknowledged sample only in memory.
	if mm.wal != nil {
		if err := mm.wal.Write(studyID, channelID, resolvedIndex, value); err != nil {
			memtableLogger.Error("wal write failed", "study_id", studyID, "err", err)
			return fmt.Errorf("wal write: %w", err)
		}
	}

	mt.Write(channelID, resolvedIndex, value)

	// Auto-flush if memtable is full
	if mt.IsFull() {
		memtableLogger.Info("memtable full, triggering auto-flush", "study_id", studyID, "size", mt.Size())
		mm.mu.RLock()
		onFlush := mm.onFlush
		mm.mu.RUnlock()

		_, err := mm.Flush(studyID, nil, onFlush)
		if err != nil {
			memtableLogger.Error("auto-flush failed", "study_id", studyID, "err", err)
			// Don't return error here - the write succeeded, flush is best-effort
		}
	}

	return nil
}

// Flush flushes a study's memtable to SSTable.
// If channels is nil, the manager falls back to its cached channel definitions
// (set via SetStudyChannels). An empty channel list results in an error to
// prevent writing SSTables with no channel directory.
func (mm *MemTableManager) Flush(studyID string, channels []domain.ChannelDef, onFlush MemTableFlushFunc) (string, error) {
	mm.mu.Lock()
	mt, ok := mm.tables[studyID]
	if channels == nil {
		if cached, found := mm.studyChannels[studyID]; found {
			channels = cached
		}
	}
	mm.mu.Unlock()

	if !ok || mt.Size() == 0 {
		memtableLogger.Debug("flush skipped: no memtable or empty", "study_id", studyID)
		return "", nil
	}
	if len(channels) == 0 {
		return "", fmt.Errorf("flush aborted: channel definitions not available for study %s", studyID)
	}

	outputPath := filepath.Join(mm.flushDir, fmt.Sprintf("%s_%d%s", studyID, time.Now().UnixMilli(), domain.SSTableFileExt))
	if err := os.MkdirAll(mm.flushDir, 0755); err != nil {
		memtableLogger.Error("create flush dir failed", "flush_dir", mm.flushDir, "err", err)
		return "", fmt.Errorf("create flush dir: %w", err)
	}

	_, err := mt.Flush(outputPath, channels, mm.blockDurationMs, mm.blockCodec, mm.lossyCodec, mm.lossyParams)
	if err != nil {
		memtableLogger.Error("flush memtable failed", "study_id", studyID, "err", err)
		return "", err
	}

	// Invoke callback if set
	if onFlush != nil {
		if err := onFlush(studyID, outputPath); err != nil {
			memtableLogger.Warn("flush callback failed", "study_id", studyID, "err", err)
			_ = os.Remove(outputPath)
			return "", fmt.Errorf("flush callback: %w", err)
		}
	}

	// Clear memtable only after the SSTable is visible in the catalog. WAL
	// checkpointing is deliberately last so a crash before metadata update can
	// still recover from WAL.
	mt.Clear()

	// Sync WAL and checkpoint persisted records
	if mm.wal != nil {
		if err := mm.wal.Sync(studyID); err != nil {
			memtableLogger.Warn("wal sync failed", "study_id", studyID, "err", err)
		}
		if err := mm.wal.Checkpoint(studyID); err != nil {
			memtableLogger.Warn("wal checkpoint failed", "study_id", studyID, "err", err)
		}
	}

	memtableLogger.Info("memtable flushed", "study_id", studyID, "output_path", outputPath)
	return outputPath, nil
}

// Recover replays WAL records into memtables
func (mm *MemTableManager) Recover(studyID string, channels []domain.ChannelDef) error {
	if mm.wal == nil {
		return nil
	}

	records, err := mm.wal.Recover(studyID)
	if err != nil {
		return fmt.Errorf("wal recover for study %s: %w", studyID, err)
	}

	if len(records) == 0 {
		memtableLogger.Debug("no WAL records to recover", "study_id", studyID)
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
		if rec.DataType == 0 || rec.DataType == domain.DataTypeADC_RAW_INT16 {
			mt.Write(rec.ChannelID, rec.SampleIndex, rec.Value)
			continue
		}
		if err := writeRecoveredTypedRecord(mt, rec); err != nil {
			return err
		}
	}

	memtableLogger.Info("recovered WAL records into memtable", "records", len(records), "study_id", studyID)

	// After recovery, auto-flush if memtable is full
	if mt.IsFull() {
		memtableLogger.Info("recovered memtable full, triggering auto-flush", "study_id", studyID)
		mm.mu.RLock()
		onFlush := mm.onFlush
		mm.mu.RUnlock()

		_, err := mm.Flush(studyID, channels, onFlush)
		if err != nil {
			memtableLogger.Error("auto-flush after recovery failed", "study_id", studyID, "err", err)
		}
	}

	return nil
}

func writeRecoveredTypedRecord(mt *MemTable, rec WALRecord) error {
	switch rec.DataType {
	case domain.DataTypeADC_RAW_INT24:
		return mt.WriteTypedContinuous(rec.ChannelID, rec.SampleIndex, rec.DataType, []int32{int32(uint32(rec.RawValue))})
	case domain.DataTypeFLOAT32:
		return mt.WriteTypedContinuous(rec.ChannelID, rec.SampleIndex, rec.DataType, []float32{math.Float32frombits(uint32(rec.RawValue))})
	case domain.DataTypeFLOAT64:
		return mt.WriteTypedContinuous(rec.ChannelID, rec.SampleIndex, rec.DataType, []float64{math.Float64frombits(rec.RawValue)})
	case domain.DataTypeINT64:
		return mt.WriteTypedContinuous(rec.ChannelID, rec.SampleIndex, rec.DataType, []int64{int64(rec.RawValue)})
	default:
		return fmt.Errorf("unsupported WAL data type: %d", rec.DataType)
	}
}

// WriteContinuousBatch appends a contiguous typed batch to a study memtable.
func (mm *MemTableManager) WriteContinuousBatch(studyID string, channelID uint16, startIndex uint64, dataType uint8, data interface{}) (int, error) {
	mm.mu.Lock()
	mt, ok := mm.tables[studyID]
	if !ok {
		mt = NewMemTable(studyID, mm.maxSize)
		mm.tables[studyID] = mt
	}
	mm.mu.Unlock()

	if err := mt.WriteTypedContinuous(channelID, startIndex, dataType, data); err != nil {
		return 0, err
	}

	count := 0
	switch dataType {
	case domain.DataTypeADC_RAW_INT16:
		if v, ok := data.([]int16); ok {
			count = len(v)
		}
	case domain.DataTypeADC_RAW_INT24:
		if v, ok := data.([]int32); ok {
			count = len(v)
		}
	case domain.DataTypeFLOAT32:
		if v, ok := data.([]float32); ok {
			count = len(v)
		}
	case domain.DataTypeFLOAT64:
		if v, ok := data.([]float64); ok {
			count = len(v)
		}
	case domain.DataTypeINT64:
		if v, ok := data.([]int64); ok {
			count = len(v)
		}
	}

	if mt.IsFull() {
		mm.mu.RLock()
		onFlush := mm.onFlush
		mm.mu.RUnlock()
		if _, err := mm.Flush(studyID, nil, onFlush); err != nil {
			memtableLogger.Warn("auto-flush after typed batch failed", "study_id", studyID, "err", err)
		}
	}
	return count, nil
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

// GetMemTableRecordCount returns the number of samples held for a study.
func (mm *MemTableManager) GetMemTableRecordCount(studyID string) int64 {
	mm.mu.RLock()
	mt, ok := mm.tables[studyID]
	mm.mu.RUnlock()
	if !ok {
		return 0
	}
	return mt.RecordCount()
}
