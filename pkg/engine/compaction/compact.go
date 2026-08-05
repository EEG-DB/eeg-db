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

const (
	maxCompactionInputs          = 8
	compactionMergeWindowSamples = uint64(1 << 20)
)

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
			return "", domain.SSTableRef{}, nil, fmt.Errorf("compaction input has no local path")
		}
		if _, statErr := os.Stat(ref.FilePath); statErr != nil {
			return "", domain.SSTableRef{}, nil, fmt.Errorf("stat compaction input %s: %w", ref.FilePath, statErr)
		}
		src = append(src, ref)
	}
	if len(src) < 2 {
		return "", domain.SSTableRef{}, nil, nil
	}

	sort.Slice(src, func(i, j int) bool { return domain.SSTableRefLess(src[i], src[j]) })
	if len(src) > maxCompactionInputs {
		src = src[:maxCompactionInputs]
	}
	var maxWriteSequence uint64
	for _, ref := range src {
		if ref.MaxWriteSequence > maxWriteSequence {
			maxWriteSequence = ref.MaxWriteSequence
		}
	}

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
	outPath = filepath.Join(outDir, fmt.Sprintf("%s_L%d_%d%s", study.StudyID, dstLevel, time.Now().UnixNano(), domain.SSTableFileExt))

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

	for windowStart := minIndex; windowStart < maxIndex; {
		windowEnd := windowStart + compactionMergeWindowSamples
		if windowEnd < windowStart || windowEnd > maxIndex {
			windowEnd = maxIndex
		}
		chunkMap := make(map[uint64][]domain.ColumnChunk)
		for _, ch := range channels {
			maxSamples := maxSamplesByChannel[ch.ChannelID]
			if maxSamples == 0 {
				maxSamples = defaultMaxSamples
			}
			merged, mergeErr := mergeChannel(files, ch, windowStart, windowEnd)
			if mergeErr != nil {
				writer.Close()
				os.Remove(outPath)
				return "", domain.SSTableRef{}, nil, mergeErr
			}
			for _, run := range merged {
				total := columnChunkCount(run)
				for _, sp := range blockseg.SpansFromRange(run.StartIndex, total, maxSamples) {
					off := int(sp.Start - run.StartIndex)
					part := sliceColumnChunk(run, off, off+int(sp.Count))
					part.StartIndex = sp.Start
					chunkMap[sp.Start] = append(chunkMap[sp.Start], part)
				}
			}
		}

		blockStarts := make([]uint64, 0, len(chunkMap))
		for blockStart := range chunkMap {
			blockStarts = append(blockStarts, blockStart)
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
		windowStart = windowEnd
	}

	if err := writer.Close(); err != nil {
		os.Remove(outPath)
		return "", domain.SSTableRef{}, nil, err
	}

	for _, ref := range src {
		removed = append(removed, ref.FilePath)
	}

	newRef = domain.SSTableRef{
		FilePath:         outPath,
		Level:            dstLevel,
		MaxWriteSequence: maxWriteSequence,
		CreatedAt:        time.Now().UTC(),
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
	case domain.DataTypeINT64:
		out.Int64 = append([]int64(nil), c.Int64[from:to]...)
	}
	return out
}

func mergeChannel(files []openFile, ch domain.ChannelDef, startIndex, endIndex uint64) ([]domain.ColumnChunk, error) {
	var chunks []domain.ColumnChunk
	for _, f := range files {
		if f.ref.Tombstone {
			continue
		}
		if f.ref.IndexRange.End > 0 && f.ref.IndexRange.End <= startIndex {
			continue
		}
		decoded, err := f.reader.ReadChannelChunksByIndex(ch.ChannelID, startIndex, endIndex)
		if err != nil {
			return nil, err
		}
		for _, chunk := range decoded {
			count := domain.ColumnChunkCount(chunk)
			chunkEnd := chunk.StartIndex + uint64(count)
			if count == 0 || chunkEnd <= startIndex || chunk.StartIndex >= endIndex {
				continue
			}
			from, to := 0, count
			if chunk.StartIndex < startIndex {
				from = int(startIndex - chunk.StartIndex)
			}
			if chunkEnd > endIndex {
				to -= int(chunkEnd - endIndex)
			}
			part := sliceColumnChunk(chunk, from, to)
			part.StartIndex = chunk.StartIndex + uint64(from)
			chunks = append(chunks, part)
		}
	}
	switch ch.DataType {
	case domain.DataTypeADC_RAW_INT16:
		return mergeIndexed[int16](ch, chunks, func(c domain.ColumnChunk) []int16 { return c.Samples }, func(c *domain.ColumnChunk, v []int16) { c.Samples = v }), nil
	case domain.DataTypeADC_RAW_INT24:
		return mergeIndexed[int32](ch, chunks, func(c domain.ColumnChunk) []int32 { return c.Samples24 }, func(c *domain.ColumnChunk, v []int32) { c.Samples24 = v }), nil
	case domain.DataTypeFLOAT32:
		return mergeIndexed[float32](ch, chunks, func(c domain.ColumnChunk) []float32 { return c.Float32 }, func(c *domain.ColumnChunk, v []float32) { c.Float32 = v }), nil
	case domain.DataTypeFLOAT64:
		return mergeIndexed[float64](ch, chunks, func(c domain.ColumnChunk) []float64 { return c.Float64 }, func(c *domain.ColumnChunk, v []float64) { c.Float64 = v }), nil
	case domain.DataTypeINT64:
		return mergeIndexed[int64](ch, chunks, func(c domain.ColumnChunk) []int64 { return c.Int64 }, func(c *domain.ColumnChunk, v []int64) { c.Int64 = v }), nil
	default:
		return nil, fmt.Errorf("unsupported channel data type %d", ch.DataType)
	}
}

func mergeIndexed[T any](ch domain.ChannelDef, chunks []domain.ColumnChunk, values func(domain.ColumnChunk) []T, set func(*domain.ColumnChunk, []T)) []domain.ColumnChunk {
	indexed := make(map[uint64]T)
	for _, chunk := range chunks { // files/chunks are oldest to newest: later values win
		for i, value := range values(chunk) {
			indexed[chunk.StartIndex+uint64(i)] = value
		}
	}
	indices := make([]uint64, 0, len(indexed))
	for index := range indexed {
		indices = append(indices, index)
	}
	sort.Slice(indices, func(i, j int) bool { return indices[i] < indices[j] })
	var out []domain.ColumnChunk
	for i := 0; i < len(indices); {
		end := i + 1
		for end < len(indices) && indices[end] == indices[end-1]+1 {
			end++
		}
		run := domain.ColumnChunk{ChannelID: ch.ChannelID, DataType: ch.DataType, StartIndex: indices[i]}
		runValues := make([]T, end-i)
		for j := i; j < end; j++ {
			runValues[j-i] = indexed[indices[j]]
		}
		set(&run, runValues)
		out = append(out, run)
		i = end
	}
	return out
}
