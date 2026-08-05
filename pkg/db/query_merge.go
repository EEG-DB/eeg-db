package db

import (
	"context"
	"fmt"
	"sort"

	"github.com/eegdb/eegdb/pkg/domain"
)

// collectChannelChunks returns storage generations oldest-to-newest. Applying
// them in this order gives retries in newer SSTables/MemTables last-write-wins
// behavior while retaining each chunk's real sample indices.
func (db *Database) collectChannelChunks(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]domain.ColumnChunk, error) {
	if startIndex >= endIndex {
		return nil, nil
	}
	// Snapshot memory first. A flush publishes its SSTable before removing the
	// immutable generation, so reading the manifest afterwards guarantees the
	// query sees the generation in memory, on disk, or (briefly) both.
	var memoryChunks []domain.ColumnChunk
	for _, table := range db.memtables.GetMemTables(studyID) {
		memoryChunks = append(memoryChunks, table.SnapshotChannelChunks(channelID)...)
	}
	manifest, err := db.store.GetSignalManifest(ctx, studyID)
	if err != nil {
		return nil, err
	}
	refs := append([]domain.SSTableRef(nil), manifest.SSTableFiles...)
	sort.SliceStable(refs, func(i, j int) bool { return domain.SSTableRefLess(refs[i], refs[j]) })
	var chunks []domain.ColumnChunk
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if ref.Tombstone {
			continue
		}
		if ref.IndexRange.End > 0 && (ref.IndexRange.End <= startIndex || ref.IndexRange.Start >= endIndex) {
			continue
		}
		reader, err := db.openSSTableReader(ref)
		if err != nil {
			return nil, fmt.Errorf("open SSTable %s: %w", ref.FilePath, err)
		}
		decoded, readErr := reader.ReadChannelChunksByIndex(channelID, startIndex, endIndex)
		reader.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read SSTable %s channel %d: %w", ref.FilePath, channelID, readErr)
		}
		chunks = append(chunks, decoded...)
	}
	chunks = append(chunks, memoryChunks...)
	return chunks, nil
}

func mergeChunkSpans[T any](chunks []domain.ColumnChunk, startIndex, endIndex uint64, values func(domain.ColumnChunk) []T) []domain.SampleSpan[T] {
	indexed := make(map[uint64]T)
	for _, chunk := range chunks {
		for i, value := range values(chunk) {
			index := chunk.StartIndex + uint64(i)
			if index >= startIndex && index < endIndex {
				indexed[index] = value
			}
		}
	}
	indices := make([]uint64, 0, len(indexed))
	for index := range indexed {
		indices = append(indices, index)
	}
	sort.Slice(indices, func(i, j int) bool { return indices[i] < indices[j] })
	var spans []domain.SampleSpan[T]
	for i := 0; i < len(indices); {
		end := i + 1
		for end < len(indices) && indices[end] == indices[end-1]+1 {
			end++
		}
		span := domain.SampleSpan[T]{StartIndex: indices[i], Values: make([]T, end-i)}
		for j := i; j < end; j++ {
			span.Values[j-i] = indexed[indices[j]]
		}
		spans = append(spans, span)
		i = end
	}
	return spans
}

func flattenSpans[T any](spans []domain.SampleSpan[T]) []T {
	var count int
	for _, span := range spans {
		count += len(span.Values)
	}
	out := make([]T, 0, count)
	for _, span := range spans {
		out = append(out, span.Values...)
	}
	return out
}

func (db *Database) queryMergedInt16(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int16, error) {
	chunks, err := db.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return flattenSpans(mergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int16 { return c.Samples })), nil
}

func (db *Database) queryMergedInt24(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int32, error) {
	chunks, err := db.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return flattenSpans(mergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int32 { return c.Samples24 })), nil
}

func (db *Database) queryMergedFloat32(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float32, error) {
	chunks, err := db.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return flattenSpans(mergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []float32 { return c.Float32 })), nil
}

func (db *Database) queryMergedFloat64(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float64, error) {
	chunks, err := db.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return flattenSpans(mergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []float64 { return c.Float64 })), nil
}

func (db *Database) queryMergedInt64(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int64, error) {
	chunks, err := db.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return flattenSpans(mergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int64 { return c.Int64 })), nil
}
