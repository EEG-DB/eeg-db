package compaction

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/sstable"
	"github.com/eegdb/eegdb/pkg/sstable/blockseg"
	"github.com/eegdb/eegdb/pkg/storage"
)

type openFile struct {
	ref    domain.SSTableRef
	reader *sstable.Reader
}

// CompactStudyL0 merges level-0 SSTables for a study into a single L1 file.
// Returns empty outPath when compaction is not needed (<2 L0 files).
func CompactStudyL0(study *storage.StudyRecord, outDir string, blockCodec eegcodec.BlockCodec) (outPath string, newRef domain.SSTableRef, removed []string, err error) {
	return compactStudyLevel(study, outDir, blockCodec, 0, 1)
}

// CompactStudyL1 merges level-1 SSTables for a study into a single L2 file.
// Returns empty outPath when compaction is not needed (<2 L1 files).
func CompactStudyL1(study *storage.StudyRecord, outDir string, blockCodec eegcodec.BlockCodec) (outPath string, newRef domain.SSTableRef, removed []string, err error) {
	return compactStudyLevel(study, outDir, blockCodec, 1, 2)
}

func compactStudyLevel(study *storage.StudyRecord, outDir string, blockCodec eegcodec.BlockCodec, srcLevel, dstLevel int) (outPath string, newRef domain.SSTableRef, removed []string, err error) {
	var src []domain.SSTableRef
	for _, ref := range study.SSTableFiles {
		if ref.Tombstone || ref.Level != srcLevel {
			continue
		}
		if ref.FilePath == "" {
			continue
		}
		if _, statErr := os.Stat(ref.FilePath); statErr != nil {
			continue
		}
		src = append(src, ref)
	}
	if len(src) < 2 {
		return "", domain.SSTableRef{}, nil, nil
	}

	sort.Slice(src, func(i, j int) bool {
		if src[i].CreatedAt.Equal(src[j].CreatedAt) {
			return src[i].IndexRange.Start < src[j].IndexRange.Start
		}
		return src[i].CreatedAt.Before(src[j].CreatedAt)
	})

	var files []openFile
	defer func() {
		for _, f := range files {
			if f.reader != nil {
				f.reader.Close()
			}
		}
	}()

	for _, ref := range src {
		r, openErr := sstable.NewReader(ref.FilePath)
		if openErr != nil {
			return "", domain.SSTableRef{}, nil, fmt.Errorf("open %s: %w", ref.FilePath, openErr)
		}
		files = append(files, openFile{ref: ref, reader: r})
	}

	blockDurationMs := files[0].reader.Header().BlockDurationMs
	if blockDurationMs == 0 {
		blockDurationMs = domain.DefaultBlockDurationMs
	}

	channels := study.Channels
	if len(channels) == 0 {
		channels = files[0].reader.Channels()
	}

	if err := os.MkdirAll(outDir, 0755); err != nil {
		return "", domain.SSTableRef{}, nil, err
	}
	outPath = filepath.Join(outDir, fmt.Sprintf("%s_L%d_%d%s", study.StudyID, dstLevel, time.Now().UnixMilli(), domain.SSTableFileExt))

	if !eegcodec.ValidBlockCodec(blockCodec) {
		blockCodec = eegcodec.BlockCodecZstd
	}
	writer, err := sstable.NewWriterWithCodec(outPath, blockDurationMs, blockCodec)
	if err != nil {
		return "", domain.SSTableRef{}, nil, err
	}
	if err := writer.WriteChannelDirectory(channels); err != nil {
		writer.Close()
		os.Remove(outPath)
		return "", domain.SSTableRef{}, nil, err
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

	minIndex := ^uint64(0)
	maxIndex := uint64(0)
	for _, ref := range src {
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
		return "", domain.SSTableRef{}, nil, nil
	}

	chunkMap := make(map[uint64][]domain.ColumnChunk)
	for _, ch := range channels {
		maxSamples := maxSamplesByChannel[ch.ChannelID]
		if maxSamples == 0 {
			maxSamples = defaultMaxSamples
		}
		merged, mergeErr := mergeChannel(files, ch, minIndex, maxIndex)
		if mergeErr != nil {
			writer.Close()
			os.Remove(outPath)
			return "", domain.SSTableRef{}, nil, mergeErr
		}
		if merged == nil {
			continue
		}
		total := columnChunkCount(*merged)
		for _, sp := range blockseg.SpansFromRange(merged.StartIndex, total, maxSamples) {
			off := int(sp.Start - merged.StartIndex)
			part := sliceColumnChunk(*merged, off, off+int(sp.Count))
			part.StartIndex = sp.Start
			chunkMap[sp.Start] = append(chunkMap[sp.Start], part)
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
			return "", domain.SSTableRef{}, nil, fmt.Errorf("write block: %w", err)
		}
	}

	if err := writer.Close(); err != nil {
		os.Remove(outPath)
		return "", domain.SSTableRef{}, nil, err
	}

	for _, ref := range src {
		removed = append(removed, ref.FilePath)
	}

	newRef = domain.SSTableRef{
		FilePath:  outPath,
		Level:     dstLevel,
		CreatedAt: time.Now().UTC(),
	}
	if fi, statErr := os.Stat(outPath); statErr == nil {
		newRef.DataSize = fi.Size()
	}
	if reader, openErr := sstable.NewReader(outPath); openErr == nil {
		hdr := reader.Header()
		newRef.IndexRange = domain.IndexRange{Start: hdr.MinIndex, End: hdr.MaxIndex}
		newRef.NumBlocks = reader.BlockCount()
		reader.Close()
	}
	return outPath, newRef, removed, nil
}

func columnChunkCount(c domain.ColumnChunk) int {
	return domain.ColumnChunkCount(c)
}

func sliceColumnChunk(c domain.ColumnChunk, from, to int) domain.ColumnChunk {
	out := domain.ColumnChunk{ChannelID: c.ChannelID, DataType: c.DataType}
	switch c.DataType {
	case domain.DataTypeADC_RAW_INT16:
		out.Samples = append([]int16(nil), c.Samples[from:to]...)
	case domain.DataTypeADC_RAW_INT24:
		out.Samples24 = append([]int32(nil), c.Samples24[from:to]...)
	case domain.DataTypeFLOAT32:
		out.Float32 = append([]float32(nil), c.Float32[from:to]...)
	case domain.DataTypeFLOAT64:
		out.Float64 = append([]float64(nil), c.Float64[from:to]...)
	}
	return out
}

func mergeChannel(files []openFile, ch domain.ChannelDef, startIndex, endIndex uint64) (*domain.ColumnChunk, error) {
	highWater := startIndex
	merged := domain.ColumnChunk{ChannelID: ch.ChannelID, DataType: ch.DataType, StartIndex: startIndex}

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
		case domain.DataTypeADC_RAW_INT16:
			var s []int16
			s, err = f.reader.ReadChannelByIndex(ch.ChannelID, effectiveStart, endIndex)
			merged.Samples = append(merged.Samples, s...)
			count = len(s)
		case domain.DataTypeADC_RAW_INT24:
			var s []int32
			s, err = f.reader.ReadChannelInt24ByIndex(ch.ChannelID, effectiveStart, endIndex)
			merged.Samples24 = append(merged.Samples24, s...)
			count = len(s)
		case domain.DataTypeFLOAT32:
			var s []float32
			s, err = f.reader.ReadChannelFloat32ByIndex(ch.ChannelID, effectiveStart, endIndex)
			merged.Float32 = append(merged.Float32, s...)
			count = len(s)
		case domain.DataTypeFLOAT64:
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
