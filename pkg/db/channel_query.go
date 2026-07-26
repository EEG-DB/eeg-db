package db

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/domain"
)

// ChunkIterator walks a channel in fixed-size overlapping windows for ML training.
type ChunkIterator struct {
	db            *DB
	studyID       string
	channelID     uint16
	windowSamples int
	stride        int
	nextIndex     uint64
	endIndex      uint64
}

// NewChunkIterator creates a sliding-window iterator over int16 channel data.
func NewChunkIterator(database *DB, studyID string, channelID uint16, startIndex, endIndex uint64, windowSamples, stride int) (*ChunkIterator, error) {
	if windowSamples <= 0 {
		return nil, fmt.Errorf("window_samples must be > 0")
	}
	if stride <= 0 {
		stride = windowSamples
	}
	if endIndex == 0 {
		endIndex = ^uint64(0)
	}
	return &ChunkIterator{
		db:            database,
		studyID:       studyID,
		channelID:     channelID,
		windowSamples: windowSamples,
		stride:        stride,
		nextIndex:     startIndex,
		endIndex:      endIndex,
	}, nil
}

// Chunk holds one window of samples.
type Chunk struct {
	StartIndex uint64
	Samples    []int16
}

// Next returns the next chunk or ok=false at end.
func (it *ChunkIterator) Next() (Chunk, bool, error) {
	if it.nextIndex >= it.endIndex {
		return Chunk{}, false, nil
	}
	chunkEnd := it.nextIndex + uint64(it.windowSamples)
	if chunkEnd > it.endIndex {
		chunkEnd = it.endIndex
	}
	if chunkEnd <= it.nextIndex {
		return Chunk{}, false, nil
	}
	samples, err := it.db.QueryChannelByIndex(it.studyID, it.channelID, it.nextIndex, chunkEnd)
	if err != nil {
		return Chunk{}, false, err
	}
	if len(samples) == 0 {
		return Chunk{}, false, nil
	}
	start := it.nextIndex
	it.nextIndex += uint64(it.stride)
	return Chunk{StartIndex: start, Samples: samples}, true, nil
}

// ChannelQueryResult is retained as an alias for callers using the DB package.
type ChannelQueryResult = application.ChannelQueryResult

// QueryChannelsByIndex loads multiple channels in parallel (int16 path).
func (db *DB) QueryChannelsByIndex(studyID string, channelIDs []uint16, startIndex, endIndex uint64, physical bool, referenceIDs []uint16) ([]ChannelQueryResult, error) {
	return db.QueryChannelsByIndexContext(context.Background(), studyID, channelIDs, startIndex, endIndex, physical, referenceIDs)
}

// QueryChannelsByIndexContext loads multiple channels in parallel and honors cancellation.
func (db *DB) QueryChannelsByIndexContext(ctx context.Context, studyID string, channelIDs []uint16, startIndex, endIndex uint64, physical bool, referenceIDs []uint16) ([]ChannelQueryResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	type item struct {
		idx    int
		result ChannelQueryResult
		err    error
	}
	ch := make(chan item, len(channelIDs))
	for i, cid := range channelIDs {
		go func(idx int, channelID uint16) {
			if err := ctx.Err(); err != nil {
				ch <- item{idx: idx, err: err}
				return
			}
			if len(referenceIDs) > 0 {
				samples, unit, err := db.QueryChannelRereferenceByIndex(studyID, channelID, referenceIDs, startIndex, endIndex)
				if err != nil {
					ch <- item{idx: idx, err: err}
					return
				}
				ch <- item{idx: idx, result: ChannelQueryResult{
					ChannelID:   channelID,
					SampleCount: len(samples),
					DataType:    "rereferenced",
					Unit:        unit,
					References:  append([]uint16(nil), referenceIDs...),
					Samples:     samples,
				}}
				return
			}

			samples, err := db.QueryChannelByIndex(studyID, channelID, startIndex, endIndex)
			if err != nil {
				ch <- item{idx: idx, err: err}
				return
			}
			res := ChannelQueryResult{
				ChannelID:   channelID,
				SampleCount: len(samples),
				DataType:    "int16",
				Samples:     samples,
			}
			if physical {
				study, stErr := db.GetStudy(studyID)
				if stErr != nil {
					ch <- item{idx: idx, err: stErr}
					return
				}
				physMin, physMax := -500.0, 500.0
				for _, c := range study.Channels {
					if c.ChannelID == channelID {
						physMin, physMax = c.PhysicalMin, c.PhysicalMax
						break
					}
				}
				phys := domain.Int16SamplesToPhysical(samples, physMin, physMax)
				res.DataType = "physical"
				res.Unit = "uV"
				res.Samples = phys
			}
			ch <- item{idx: idx, result: res}
		}(i, cid)
	}
	out := make([]ChannelQueryResult, len(channelIDs))
	for range channelIDs {
		var it item
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case it = <-ch:
		}
		if it.err != nil {
			return nil, it.err
		}
		out[it.idx] = it.result
	}
	return out, nil
}

// QueryChannelRereferenceByIndex returns target channel physical values after
// subtracting the average physical value of one or more reference channels.
func (db *DB) QueryChannelRereferenceByIndex(studyID string, channelID uint16, referenceIDs []uint16, startIndex, endIndex uint64) ([]float64, string, error) {
	if len(referenceIDs) == 0 {
		return nil, "", fmt.Errorf("at least one reference channel is required")
	}
	study, err := db.GetStudy(studyID)
	if err != nil {
		return nil, "", err
	}
	targetDef, ok := findChannelDef(study, channelID)
	if !ok {
		return nil, "", fmt.Errorf("channel %d not found", channelID)
	}
	if targetDef.DataType != domain.DataTypeADC_RAW_INT16 {
		return nil, "", fmt.Errorf("rereference requires int16 channel %d", channelID)
	}

	targetRaw, err := db.QueryChannelByIndex(studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, "", err
	}
	targetPhys := domain.Int16SamplesToPhysical(targetRaw, targetDef.PhysicalMin, targetDef.PhysicalMax)
	minLen := len(targetPhys)
	refPhys := make([][]float64, 0, len(referenceIDs))
	for _, refID := range referenceIDs {
		refDef, ok := findChannelDef(study, refID)
		if !ok {
			return nil, "", fmt.Errorf("reference channel %d not found", refID)
		}
		if refDef.DataType != domain.DataTypeADC_RAW_INT16 {
			return nil, "", fmt.Errorf("rereference requires int16 reference channel %d", refID)
		}
		raw, err := db.QueryChannelByIndex(studyID, refID, startIndex, endIndex)
		if err != nil {
			return nil, "", err
		}
		phys := domain.Int16SamplesToPhysical(raw, refDef.PhysicalMin, refDef.PhysicalMax)
		if len(phys) < minLen {
			minLen = len(phys)
		}
		refPhys = append(refPhys, phys)
	}

	out := make([]float64, minLen)
	for i := 0; i < minLen; i++ {
		refSum := 0.0
		for _, ref := range refPhys {
			refSum += ref[i]
		}
		out[i] = targetPhys[i] - refSum/float64(len(refPhys))
	}
	unit := targetDef.Unit
	if unit == "" {
		unit = "uV"
	}
	return out, unit, nil
}

// QueryChannelRereferenceRange reads a time range in microseconds and applies
// query-time re-referencing.
func (db *DB) QueryChannelRereferenceRange(studyID string, channelID uint16, referenceIDs []uint16, startTime, endTime int64) ([]float64, string, error) {
	study, err := db.GetStudy(studyID)
	if err != nil {
		return nil, "", err
	}
	targetDef, ok := findChannelDef(study, channelID)
	if !ok {
		return nil, "", fmt.Errorf("channel %d not found", channelID)
	}
	sampleRate := targetDef.SampleRate
	if sampleRate <= 0 {
		sampleRate = 512
	}
	startIndex := uint64(float64(startTime) * sampleRate / 1e6)
	endIndex := uint64(float64(endTime) * sampleRate / 1e6)
	return db.QueryChannelRereferenceByIndex(studyID, channelID, referenceIDs, startIndex, endIndex)
}

func findChannelDef(study *domain.Study, channelID uint16) (domain.ChannelDef, bool) {
	for _, ch := range study.Channels {
		if ch.ChannelID == channelID {
			return ch, true
		}
	}
	return domain.ChannelDef{}, false
}
