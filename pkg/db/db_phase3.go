package db

import (
	"fmt"

	"github.com/eegdb/eegdb/pkg/common"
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

// ChannelQueryResult holds samples for one channel in a multi-channel query.
type ChannelQueryResult struct {
	ChannelID   uint16      `json:"channel_id"`
	SampleCount int         `json:"sample_count"`
	DataType    string      `json:"data_type"`
	Samples     interface{} `json:"samples"`
}

// QueryChannelsByIndex loads multiple channels in parallel (int16 path).
func (db *DB) QueryChannelsByIndex(studyID string, channelIDs []uint16, startIndex, endIndex uint64, physical bool) ([]ChannelQueryResult, error) {
	type item struct {
		idx    int
		result ChannelQueryResult
		err    error
	}
	ch := make(chan item, len(channelIDs))
	for i, cid := range channelIDs {
		go func(idx int, channelID uint16) {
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
				phys := common.Int16SamplesToPhysical(samples, physMin, physMax)
				res.DataType = "physical"
				res.Samples = phys
			}
			ch <- item{idx: idx, result: res}
		}(i, cid)
	}
	out := make([]ChannelQueryResult, len(channelIDs))
	for range channelIDs {
		it := <-ch
		if it.err != nil {
			return nil, it.err
		}
		out[it.idx] = it.result
	}
	return out, nil
}
