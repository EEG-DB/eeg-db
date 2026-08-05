package engine

import (
	"fmt"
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
	typed     map[uint16]*TypedBatchSkipList
	mu        sync.RWMutex
	size      int64 // approximate size in bytes
	maxSize   int64
	createdAt time.Time
	minIndex  uint64
	maxIndex  uint64
	hasData   bool
	nextIndex map[uint16]uint64 // channelID -> next expected sample index
}

// NewMemTable creates a new MemTable for a study
func NewMemTable(studyID string, maxSize int64) *MemTable {
	memtableLogger.Debug("creating memtable", "study_id", studyID, "max_size", maxSize)
	return &MemTable{
		studyID:   studyID,
		records:   make(map[uint16][]MemTableRecord),
		typed:     make(map[uint16]*TypedBatchSkipList),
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

	if !mt.hasData || sampleIndex < mt.minIndex {
		mt.minIndex = sampleIndex
	}
	if sampleIndex > mt.maxIndex {
		mt.maxIndex = sampleIndex
	}
	mt.hasData = true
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

		if !mt.hasData || sampleIndices[i] < mt.minIndex {
			mt.minIndex = sampleIndices[i]
		}
		if sampleIndices[i] > mt.maxIndex {
			mt.maxIndex = sampleIndices[i]
		}
		mt.hasData = true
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
		tb = NewTypedBatchSkipList()
		mt.typed[channelID] = tb
	}
	oldBytes, newBytes, err := tb.Insert(startIndex, dataType, data)
	if err != nil {
		return err
	}
	mt.size += newBytes - oldBytes
	added := typedValueCount(dataType, data)
	last := startIndex + uint64(added) - 1
	if last > mt.maxIndex {
		mt.maxIndex = last
	}
	if !mt.hasData || startIndex < mt.minIndex {
		mt.minIndex = startIndex
	}
	if added > 0 && startIndex+uint64(added) > mt.nextIndex[channelID] {
		mt.nextIndex[channelID] = startIndex + uint64(added)
	}
	mt.hasData = true
	return nil
}

// ReadTypedFloat32Range reads float32 from in-memory typed buffer.
func (mt *MemTable) ReadTypedFloat32Range(channelID uint16, startIndex, endIndex uint64) []float32 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return readTypedRuns(mt.typed[channelID], startIndex, endIndex, func(b *TypedChannelBuffer, start, end uint64) []float32 { return b.ReadFloat32ByIndex(start, end) })
}

// ReadTypedInt24Range reads int24 from in-memory typed buffer.
func (mt *MemTable) ReadTypedInt24Range(channelID uint16, startIndex, endIndex uint64) []int32 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return readTypedRuns(mt.typed[channelID], startIndex, endIndex, func(b *TypedChannelBuffer, start, end uint64) []int32 { return b.ReadInt24ByIndex(start, end) })
}

// ReadTypedFloat64Range reads float64 from in-memory typed buffer.
func (mt *MemTable) ReadTypedFloat64Range(channelID uint16, startIndex, endIndex uint64) []float64 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return readTypedRuns(mt.typed[channelID], startIndex, endIndex, func(b *TypedChannelBuffer, start, end uint64) []float64 { return b.ReadFloat64ByIndex(start, end) })
}

// ReadTypedInt64Range reads int64 from in-memory typed buffer.
func (mt *MemTable) ReadTypedInt64Range(channelID uint16, startIndex, endIndex uint64) []int64 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return readTypedRuns(mt.typed[channelID], startIndex, endIndex, func(b *TypedChannelBuffer, start, end uint64) []int64 { return b.ReadInt64ByIndex(start, end) })
}

// ReadTypedInt16Range reads int16 continuous-upload batches from the skip list.
func (mt *MemTable) ReadTypedInt16Range(channelID uint16, startIndex, endIndex uint64) []int16 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return readTypedRuns(mt.typed[channelID], startIndex, endIndex, func(b *TypedChannelBuffer, start, end uint64) []int16 {
		return b.ReadInt16ByIndex(start, end)
	})
}

func readTypedRuns[T any](list *TypedBatchSkipList, startIndex, endIndex uint64, read func(*TypedChannelBuffer, uint64, uint64) []T) []T {
	if list == nil || startIndex >= endIndex {
		return nil
	}
	for _, run := range list.materialize() {
		runEnd := run.StartIndex + uint64(run.count())
		if startIndex >= run.StartIndex && startIndex < runEnd {
			return read(run, startIndex, endIndex)
		}
	}
	return nil
}

// ReadChannel reads all records for a channel
func (mt *MemTable) ReadChannel(channelID uint16) []MemTableRecord {
	mt.mu.RLock()
	defer mt.mu.RUnlock()

	return append([]MemTableRecord(nil), mt.records[channelID]...)
}

// ReadChannelRange reads records for a channel in a sample index range [start, end).
func (mt *MemTable) ReadChannelRange(channelID uint16, start, end uint64) []MemTableRecord {
	mt.mu.RLock()
	defer mt.mu.RUnlock()

	indexed := make(map[uint64]MemTableRecord)
	for _, record := range mt.records[channelID] {
		if record.SampleIndex >= start && record.SampleIndex < end {
			indexed[record.SampleIndex] = record
		}
	}
	out := make([]MemTableRecord, 0, len(indexed))
	for _, record := range indexed {
		out = append(out, record)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SampleIndex < out[j].SampleIndex })
	return out
}

// SnapshotChannelChunks returns this generation's channel data with sample
// indices preserved. Sparse int16 records are grouped into contiguous chunks;
// typed upload batches are already materialized with last-write-wins semantics.
func (mt *MemTable) SnapshotChannelChunks(channelID uint16) []domain.ColumnChunk {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	var chunks []domain.ColumnChunk
	if records := mt.records[channelID]; len(records) > 0 {
		indexed := make(map[uint64]int16, len(records))
		for _, record := range records {
			indexed[record.SampleIndex] = record.Value
		}
		indices := make([]uint64, 0, len(indexed))
		for index := range indexed {
			indices = append(indices, index)
		}
		sort.Slice(indices, func(i, j int) bool { return indices[i] < indices[j] })
		for i := 0; i < len(indices); {
			end := i + 1
			for end < len(indices) && indices[end] == indices[end-1]+1 {
				end++
			}
			values := make([]int16, end-i)
			for j := i; j < end; j++ {
				values[j-i] = indexed[indices[j]]
			}
			chunks = append(chunks, domain.ColumnChunk{ChannelID: channelID, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: indices[i], Samples: values})
			i = end
		}
	}
	if batches := mt.typed[channelID]; batches != nil {
		for _, run := range batches.materialize() {
			chunks = append(chunks, run.toColumnChunk(channelID))
		}
	}
	return chunks
}

// Size returns approximate size in bytes
func (mt *MemTable) Size() int64 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return mt.size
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
	var minIndex, maxIndex uint64
	hasData := false
	for _, records := range mt.records {
		for _, record := range records {
			if !hasData || record.SampleIndex < minIndex {
				minIndex = record.SampleIndex
			}
			if !hasData || record.SampleIndex > maxIndex {
				maxIndex = record.SampleIndex
			}
			hasData = true
		}
	}
	for _, batches := range mt.typed {
		for node := batches.head.forward[0]; node != nil; node = node.forward[0] {
			count := node.buffer.count()
			if count == 0 {
				continue
			}
			end := node.start + uint64(count) - 1
			if !hasData || node.start < minIndex {
				minIndex = node.start
			}
			if !hasData || end > maxIndex {
				maxIndex = end
			}
			hasData = true
		}
	}
	return minIndex, maxIndex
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
		indexed := make(map[uint64]int16, len(recs))
		for _, rec := range recs {
			indexed[rec.SampleIndex] = rec.Value
		}
		indices := make([]uint64, 0, len(indexed))
		for index := range indexed {
			indices = append(indices, index)
		}
		sort.Slice(indices, func(i, j int) bool { return indices[i] < indices[j] })
		for _, sp := range blockseg.SpansFromIndices(indices, maxSamples) {
			samples := make([]int16, sp.Count)
			for offset := uint64(0); offset < sp.Count; offset++ {
				samples[offset] = indexed[sp.Start+offset]
			}
			chunkMap[sp.Start] = append(chunkMap[sp.Start], domain.ColumnChunk{
				ChannelID:  chID,
				DataType:   domain.DataTypeADC_RAW_INT16,
				Samples:    samples,
				StartIndex: sp.Start,
			})
		}
	}

	for chID, batches := range mt.typed {
		maxSamples := maxSamplesByChannel[chID]
		if maxSamples == 0 {
			maxSamples = defaultMaxSamples
		}
		for _, tb := range batches.materialize() {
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
	mt.typed = make(map[uint16]*TypedBatchSkipList)
	mt.size = 0
	mt.minIndex = 0
	mt.maxIndex = 0
	mt.hasData = false
	// Note: nextIndex is preserved across flushes to maintain continuity
}
