package db

import (
	"context"
	"sort"

	"github.com/eegdb/eegdb/pkg/domain"
)

// collectChannelChunks returns storage generations oldest-to-newest. Applying
// them in this order gives retries in newer SSTables/MemTables last-write-wins
// behavior while retaining each chunk's real sample indices.
func (db *Database) collectChannelChunks(ctx context.Context, studyID string, channelID uint16) ([]domain.ColumnChunk, error) {
	manifest, err := db.store.GetSignalManifest(ctx, studyID)
	if err != nil {
		return nil, err
	}
	refs := append([]domain.SSTableRef(nil), manifest.SSTableFiles...)
	sort.SliceStable(refs, func(i, j int) bool {
		if refs[i].CreatedAt.Equal(refs[j].CreatedAt) {
			return refs[i].IndexRange.Start < refs[j].IndexRange.Start
		}
		return refs[i].CreatedAt.Before(refs[j].CreatedAt)
	})
	var chunks []domain.ColumnChunk
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if ref.Tombstone {
			continue
		}
		reader, err := db.openSSTableReader(ref)
		if err != nil {
			db.logger.Warn("skip unreadable SSTable", "path", ref.FilePath, "err", err)
			continue
		}
		decoded, readErr := reader.ReadChannelChunks(channelID)
		reader.Close()
		if readErr != nil {
			db.logger.Warn("skip corrupt SSTable channel", "channel_id", channelID, "path", ref.FilePath, "err", readErr)
			continue
		}
		chunks = append(chunks, decoded...)
	}
	for _, table := range db.memtables.GetMemTables(studyID) {
		chunks = append(chunks, table.SnapshotChannelChunks(channelID)...)
	}
	return chunks, nil
}

func mergeChunkRange[T any](chunks []domain.ColumnChunk, startIndex, endIndex uint64, values func(domain.ColumnChunk) []T) []T {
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
	out := make([]T, len(indices))
	for i, index := range indices {
		out[i] = indexed[index]
	}
	return out
}

func (db *Database) queryMergedInt16(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int16, error) {
	chunks, err := db.collectChannelChunks(ctx, studyID, channelID)
	if err != nil {
		return nil, err
	}
	return mergeChunkRange(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int16 { return c.Samples }), nil
}

func (db *Database) queryMergedInt24(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int32, error) {
	chunks, err := db.collectChannelChunks(ctx, studyID, channelID)
	if err != nil {
		return nil, err
	}
	return mergeChunkRange(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int32 { return c.Samples24 }), nil
}

func (db *Database) queryMergedFloat32(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float32, error) {
	chunks, err := db.collectChannelChunks(ctx, studyID, channelID)
	if err != nil {
		return nil, err
	}
	return mergeChunkRange(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []float32 { return c.Float32 }), nil
}

func (db *Database) queryMergedFloat64(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float64, error) {
	chunks, err := db.collectChannelChunks(ctx, studyID, channelID)
	if err != nil {
		return nil, err
	}
	return mergeChunkRange(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []float64 { return c.Float64 }), nil
}

func (db *Database) queryMergedInt64(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int64, error) {
	chunks, err := db.collectChannelChunks(ctx, studyID, channelID)
	if err != nil {
		return nil, err
	}
	return mergeChunkRange(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int64 { return c.Int64 }), nil
}
