package db

import (
	"context"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/query"
)

func (db *Database) QueryChannelFloat32Range(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]float32, error) {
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
	return db.QueryChannelFloat32ByIndex(ctx, studyID, channelID, startIndex, endIndex)
}

// QueryChannelFloat32ByIndex reads float32 samples in [startIndex, endIndex).
func (db *Database) QueryChannelFloat32ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	memTables := db.memtables.GetMemTables(studyID)
	manifest, err := db.store.GetSignalManifest(ctx, studyID)
	if err != nil {
		return nil, err
	}

	var all []float32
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
			continue
		}
		samples, err := reader.ReadChannelFloat32ByIndex(channelID, effectiveStart, endIndex)
		reader.Close()
		if err != nil {
			continue
		}
		all = append(all, samples...)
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
		samples := mt.ReadTypedFloat32Range(channelID, memStart, endIndex)
		all = append(all, samples...)
		highWater = memStart + uint64(len(samples))
	}
	return all, nil
}

// QueryChannelFloat64Range reads float64 samples in a time range (microseconds).
func (db *Database) QueryChannelFloat64Range(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]float64, error) {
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
	return db.QueryChannelFloat64ByIndex(ctx, studyID, channelID, startIndex, endIndex)
}

// QueryChannelFloat64ByIndex reads float64 samples in [startIndex, endIndex).
func (db *Database) QueryChannelFloat64ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	memTables := db.memtables.GetMemTables(studyID)
	manifest, err := db.store.GetSignalManifest(ctx, studyID)
	if err != nil {
		return nil, err
	}

	var all []float64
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
			continue
		}
		samples, err := reader.ReadChannelFloat64ByIndex(channelID, effectiveStart, endIndex)
		reader.Close()
		if err != nil {
			continue
		}
		all = append(all, samples...)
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
		samples := mt.ReadTypedFloat64Range(channelID, memStart, endIndex)
		all = append(all, samples...)
		highWater = memStart + uint64(len(samples))
	}
	return all, nil
}

// QueryChannelInt64Range reads int64 samples in a time range (microseconds).
func (db *Database) QueryChannelInt64Range(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]int64, error) {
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
	return db.QueryChannelInt64ByIndex(ctx, studyID, channelID, startIndex, endIndex)
}

// QueryChannelInt64ByIndex reads int64 samples in [startIndex, endIndex).
func (db *Database) QueryChannelInt64ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	memTables := db.memtables.GetMemTables(studyID)
	manifest, err := db.store.GetSignalManifest(ctx, studyID)
	if err != nil {
		return nil, err
	}

	var all []int64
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
			continue
		}
		samples, err := reader.ReadChannelInt64ByIndex(channelID, effectiveStart, endIndex)
		reader.Close()
		if err != nil {
			continue
		}
		all = append(all, samples...)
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
		samples := mt.ReadTypedInt64Range(channelID, memStart, endIndex)
		all = append(all, samples...)
		highWater = memStart + uint64(len(samples))
	}
	return all, nil
}

// QueryChannelDownsample returns downsampled int16 channel data.
func (db *Database) QueryChannelDownsample(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64, factor int, method string) ([]int16, float64, error) {
	samples, err := db.QueryChannelByIndex(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, 0, err
	}
	out, err := query.DownsampleInt16(samples, factor, method)
	if err != nil {
		return nil, 0, err
	}
	channel, err := db.store.GetChannelDefinition(ctx, studyID, channelID)
	if err != nil {
		return nil, 0, err
	}
	rate := channel.SampleRate
	if rate <= 0 {
		rate = 512
	}
	effective := rate / float64(factor)
	return out, effective, nil
}

// AppendEvents merges events into study metadata.
