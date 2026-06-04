package compaction

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/sstable"
)

type openFile struct {
	ref    common.SSTableRef
	reader *sstable.Reader
}

// CompactStudyL0 merges level-0 SSTables for a study into a single L1 file.
// Returns empty outPath when compaction is not needed (<2 L0 files).
func CompactStudyL0(study *common.Study, outDir string) (outPath string, newRef common.SSTableRef, removed []string, err error) {
	var l0 []common.SSTableRef
	for _, ref := range study.SSTableFiles {
		if ref.Tombstone || ref.Level > 0 {
			continue
		}
		if ref.FilePath == "" {
			continue
		}
		if _, statErr := os.Stat(ref.FilePath); statErr != nil {
			continue
		}
		l0 = append(l0, ref)
	}
	if len(l0) < 2 {
		return "", common.SSTableRef{}, nil, nil
	}

	sort.Slice(l0, func(i, j int) bool {
		if l0[i].CreatedAt.Equal(l0[j].CreatedAt) {
			return l0[i].IndexRange.Start < l0[j].IndexRange.Start
		}
		return l0[i].CreatedAt.Before(l0[j].CreatedAt)
	})

	var files []openFile
	defer func() {
		for _, f := range files {
			if f.reader != nil {
				f.reader.Close()
			}
		}
	}()

	for _, ref := range l0 {
		r, openErr := sstable.NewReader(ref.FilePath)
		if openErr != nil {
			return "", common.SSTableRef{}, nil, fmt.Errorf("open %s: %w", ref.FilePath, openErr)
		}
		files = append(files, openFile{ref: ref, reader: r})
	}

	blockDurationMs := files[0].reader.Header().BlockDurationMs
	if blockDurationMs == 0 {
		blockDurationMs = common.DefaultBlockDurationMs
	}

	channels := study.Channels
	if len(channels) == 0 {
		channels = files[0].reader.Channels()
	}

	if err := os.MkdirAll(outDir, 0755); err != nil {
		return "", common.SSTableRef{}, nil, err
	}
	outPath = filepath.Join(outDir, fmt.Sprintf("%s_L1_%d%s", study.StudyID, time.Now().UnixMilli(), common.SSTableFileExt))

	writer, err := sstable.NewWriter(outPath, blockDurationMs)
	if err != nil {
		return "", common.SSTableRef{}, nil, err
	}
	if err := writer.WriteChannelDirectory(channels); err != nil {
		writer.Close()
		os.Remove(outPath)
		return "", common.SSTableRef{}, nil, err
	}

	blockSamplesByChannel := make(map[uint16]uint64, len(channels))
	for _, ch := range channels {
		rate := ch.SampleRate
		if rate <= 0 {
			rate = 512
		}
		blockSamplesByChannel[ch.ChannelID] = uint64(math.Ceil(float64(blockDurationMs) / 1000.0 * rate))
	}
	defaultBlockSamples := uint64(math.Ceil(float64(blockDurationMs) / 1000.0 * 512))

	minIndex := ^uint64(0)
	maxIndex := uint64(0)
	for _, ref := range l0 {
		if ref.IndexRange.Start < minIndex {
			minIndex = ref.IndexRange.Start
		}
		if ref.IndexRange.End > maxIndex {
			maxIndex = ref.IndexRange.End
		}
	}
	if maxIndex <= minIndex {
		writer.Close()
		os.Remove(outPath)
		return "", common.SSTableRef{}, nil, nil
	}

	chunkMap := make(map[uint64][]common.ColumnChunk)
	for _, ch := range channels {
		blockSize := blockSamplesByChannel[ch.ChannelID]
		if blockSize == 0 {
			blockSize = defaultBlockSamples
		}
		merged, mergeErr := mergeChannel(files, ch, minIndex, maxIndex)
		if mergeErr != nil {
			writer.Close()
			os.Remove(outPath)
			return "", common.SSTableRef{}, nil, mergeErr
		}
		if merged == nil {
			continue
		}
		total := columnChunkCount(*merged)
		for offset := 0; offset < total; {
			absStart := merged.StartIndex + uint64(offset)
			blockStart := (absStart / blockSize) * blockSize
			segEnd := offset + int(blockSize-(absStart-blockStart))
			if segEnd > total {
				segEnd = total
			}
			part := sliceColumnChunk(*merged, offset, segEnd)
			part.StartIndex = merged.StartIndex + uint64(offset)
			chunkMap[blockStart] = append(chunkMap[blockStart], part)
			offset = segEnd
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
			os.Remove(outPath)
			return "", common.SSTableRef{}, nil, fmt.Errorf("write block: %w", err)
		}
	}

	if err := writer.Close(); err != nil {
		os.Remove(outPath)
		return "", common.SSTableRef{}, nil, err
	}

	for _, ref := range l0 {
		if err := sstable.MarkTombstone(ref.FilePath); err != nil {
			return "", common.SSTableRef{}, nil, fmt.Errorf("tombstone %s: %w", ref.FilePath, err)
		}
		removed = append(removed, ref.FilePath)
	}

	newRef = common.SSTableRef{
		FilePath:  outPath,
		Level:     1,
		CreatedAt: time.Now().UTC(),
	}
	if fi, statErr := os.Stat(outPath); statErr == nil {
		newRef.DataSize = fi.Size()
	}
	if reader, openErr := sstable.NewReader(outPath); openErr == nil {
		hdr := reader.Header()
		newRef.IndexRange = common.IndexRange{Start: hdr.MinIndex, End: hdr.MaxIndex}
		newRef.NumBlocks = reader.BlockCount()
		reader.Close()
	}
	return outPath, newRef, removed, nil
}

func columnChunkCount(c common.ColumnChunk) int {
	return common.ColumnChunkCount(c)
}

func sliceColumnChunk(c common.ColumnChunk, from, to int) common.ColumnChunk {
	out := common.ColumnChunk{ChannelID: c.ChannelID, DataType: c.DataType}
	switch c.DataType {
	case common.DataTypeADC_RAW_INT16:
		out.Samples = append([]int16(nil), c.Samples[from:to]...)
	case common.DataTypeADC_RAW_INT24:
		out.Samples24 = append([]int32(nil), c.Samples24[from:to]...)
	case common.DataTypeFLOAT32:
		out.Float32 = append([]float32(nil), c.Float32[from:to]...)
	case common.DataTypeFLOAT64:
		out.Float64 = append([]float64(nil), c.Float64[from:to]...)
	}
	return out
}

func mergeChannel(files []openFile, ch common.ChannelDef, startIndex, endIndex uint64) (*common.ColumnChunk, error) {
	highWater := startIndex
	merged := common.ColumnChunk{ChannelID: ch.ChannelID, DataType: ch.DataType, StartIndex: startIndex}

	for _, f := range files {
		if f.ref.Tombstone {
			continue
		}
		if f.ref.IndexRange.End > 0 && f.ref.IndexRange.End <= highWater {
			continue
		}
		effectiveStart := highWater
		if effectiveStart < startIndex {
			effectiveStart = startIndex
		}

		var count int
		var err error
		switch ch.DataType {
		case common.DataTypeADC_RAW_INT16:
			var s []int16
			s, err = f.reader.ReadChannelByIndex(ch.ChannelID, effectiveStart, endIndex)
			merged.Samples = append(merged.Samples, s...)
			count = len(s)
		case common.DataTypeADC_RAW_INT24:
			var s []int32
			s, err = f.reader.ReadChannelInt24ByIndex(ch.ChannelID, effectiveStart, endIndex)
			merged.Samples24 = append(merged.Samples24, s...)
			count = len(s)
		case common.DataTypeFLOAT32:
			var s []float32
			s, err = f.reader.ReadChannelFloat32ByIndex(ch.ChannelID, effectiveStart, endIndex)
			merged.Float32 = append(merged.Float32, s...)
			count = len(s)
		case common.DataTypeFLOAT64:
			var s []float64
			s, err = f.reader.ReadChannelFloat64ByIndex(ch.ChannelID, effectiveStart, endIndex)
			merged.Float64 = append(merged.Float64, s...)
			count = len(s)
		default:
			continue
		}
		if err != nil || count == 0 {
			continue
		}
		if f.ref.IndexRange.End > highWater {
			highWater = f.ref.IndexRange.End
		} else if end := effectiveStart + uint64(count); end > highWater {
			highWater = end
		}
	}
	if columnChunkCount(merged) == 0 {
		return nil, nil
	}
	return &merged, nil
}
