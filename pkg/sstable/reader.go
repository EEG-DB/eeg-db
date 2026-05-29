package sstable

import (
	"fmt"
	"hash/crc32"
	"io"
	"os"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/compress"
)

const mmapThresholdBytes = 64 * 1024 * 1024 // 64MB

var readerLogger = common.L("sstable.reader")

// Reader reads SSTable files
type Reader struct {
	path           string
	file           *os.File
	data           []byte // mmap or read into memory
	header         FileHeader
	channels       []common.ChannelDef
	blockEntries   []BlockIndexEntry
	channelEntries []ChannelIndexEntry
	footer         FileFooter
	useMmap        bool
}

// NewReader opens an SSTable file for reading
func NewReader(path string) (*Reader, error) {
	defer common.StartTimer(readerLogger, "open", "path", path)()
	readerLogger.Debug("opening sstable", "path", path)
	file, err := os.Open(path)
	if err != nil {
		readerLogger.Error("open sstable failed", "path", path, "err", err)
		return nil, fmt.Errorf("open sstable: %w", err)
	}

	info, err := file.Stat()
	if err != nil {
		file.Close()
		readerLogger.Error("stat sstable failed", "path", path, "err", err)
		return nil, fmt.Errorf("stat sstable: %w", err)
	}

	fileSize := info.Size()
	r := &Reader{
		path: path,
		file: file,
	}

	if fileSize >= mmapThresholdBytes {
		data, err := mapFileReadOnly(file, fileSize)
		if err != nil {
			file.Close()
			readerLogger.Error("mmap sstable failed", "path", path, "err", err)
			return nil, fmt.Errorf("mmap sstable: %w", err)
		}
		r.data = data
		r.useMmap = true
		readerLogger.Debug("sstable mapped with mmap", "path", path, "size", fileSize)
	} else {
		r.data = make([]byte, fileSize)
		if _, err := io.ReadFull(file, r.data); err != nil {
			file.Close()
			readerLogger.Error("read sstable failed", "path", path, "err", err)
			return nil, fmt.Errorf("read sstable: %w", err)
		}
	}

	// Parse header
	if err := r.header.Deserialize(r.data[0:64]); err != nil {
		return nil, fmt.Errorf("parse header: %w", err)
	}

	if err := r.header.Validate(); err != nil {
		readerLogger.Error("validate sstable header failed", "path", path, "err", err)
		return nil, err
	}

	// Verify header CRC
	expectedCRC := r.header.HeaderCRC32
	r.header.HeaderCRC32 = 0
	computedCRC := r.header.ComputeCRC()
	if computedCRC != expectedCRC {
		return nil, fmt.Errorf("header CRC mismatch: expected %x, got %x", expectedCRC, computedCRC)
	}
	r.header.HeaderCRC32 = expectedCRC // restore

	// Parse channel directory
	if r.header.NumChannels > 0 {
		offset := r.header.ChannelDirOffset
		for i := 0; i < int(r.header.NumChannels); i++ {
			start := offset + uint64(i*ChannelDirectoryEntrySize)
			end := start + uint64(ChannelDirectoryEntrySize)
			if end > uint64(len(r.data)) {
				return nil, fmt.Errorf("channel directory truncated")
			}
			ch, err := DeserializeChannelDef(r.data[start:end])
			if err != nil {
				return nil, fmt.Errorf("parse channel %d: %w", i, err)
			}
			r.channels = append(r.channels, ch)
		}
	}

	// Parse footer
	if len(r.data) >= FileFooterSize {
		footerStart := len(r.data) - FileFooterSize
		if err := r.footer.Deserialize(r.data[footerStart:]); err != nil {
			return nil, fmt.Errorf("parse footer: %w", err)
		}
	}

	// Parse block index
	if r.footer.BlockIndexOffset > 0 && r.header.NumBlocks > 0 {
		offset := r.footer.BlockIndexOffset
		for i := 0; i < int(r.header.NumBlocks); i++ {
			start := offset + uint64(i*BlockIndexEntrySize)
			end := start + uint64(BlockIndexEntrySize)
			if end > uint64(len(r.data)) {
				return nil, fmt.Errorf("block index truncated")
			}
			var entry BlockIndexEntry
			if err := entry.Deserialize(r.data[start:end]); err != nil {
				return nil, fmt.Errorf("parse block index %d: %w", i, err)
			}
			r.blockEntries = append(r.blockEntries, entry)
		}
	}

	// Parse channel index
	if r.footer.ChannelIndexOffset > 0 && r.header.NumChannels > 0 {
		offset := r.footer.ChannelIndexOffset
		for i := 0; i < int(r.header.NumChannels); i++ {
			start := offset + uint64(i*ChannelIndexEntrySize)
			end := start + uint64(ChannelIndexEntrySize)
			if end > uint64(len(r.data)) {
				return nil, fmt.Errorf("channel index truncated")
			}
			var entry ChannelIndexEntry
			if err := entry.Deserialize(r.data[start:end]); err != nil {
				return nil, fmt.Errorf("parse channel index %d: %w", i, err)
			}
			r.channelEntries = append(r.channelEntries, entry)
		}
	}

	readerLogger.Debug("sstable opened", "path", path, "channels", r.header.NumChannels, "blocks", r.header.NumBlocks, "size", fileSize)
	return r, nil
}

// Channels returns channel definitions
func (r *Reader) Channels() []common.ChannelDef {
	return r.channels
}

// Header returns file header
func (r *Reader) Header() FileHeader {
	return r.header
}

// ReadChannel reads all samples for a channel across all blocks
func (r *Reader) ReadChannel(channelID uint16) ([]int16, error) {
	defer common.StartTimer(readerLogger, "read_channel", "channel_id", channelID, "path", r.path)()
	readerLogger.Debug("read channel", "channel_id", channelID, "path", r.path)
	// Find channel index entry
	var cie *ChannelIndexEntry
	for i := range r.channelEntries {
		if r.channelEntries[i].ChannelID == channelID {
			cie = &r.channelEntries[i]
			break
		}
	}
	if cie == nil {
		readerLogger.Warn("channel not found", "channel_id", channelID, "path", r.path)
		return nil, fmt.Errorf("channel %d not found", channelID)
	}

	if cie.NumBlocks == 0 {
		return []int16{}, nil
	}

	// Read blocks
	var allSamples []int16
	firstIdx := int(cie.FirstBlockIdx)
	for i := 0; i < int(cie.NumBlocks); i++ {
		blockIdx := firstIdx + i
		if blockIdx >= len(r.blockEntries) {
			return nil, fmt.Errorf("block index out of range: %d", blockIdx)
		}
		entry := r.blockEntries[blockIdx]
		samples, err := r.readBlockChannel(entry.Offset, entry.Size, channelID)
		if err != nil {
			readerLogger.Error("read block for channel failed", "block_idx", blockIdx, "channel_id", channelID, "err", err)
			return nil, fmt.Errorf("read block %d: %w", blockIdx, err)
		}
		allSamples = append(allSamples, samples...)
	}

	readerLogger.Debug("read channel complete", "channel_id", channelID, "samples", len(allSamples))
	return allSamples, nil
}

// ReadChannelRange reads a channel for a specific time range (in microseconds).
// Converts time to sample index using the channel's sample rate, then delegates to ReadChannelByIndex.
func (r *Reader) ReadChannelRange(channelID uint16, startTime, endTime int64) ([]int16, error) {
	// Find channel sample rate
	var sampleRate float64
	for _, ch := range r.channels {
		if ch.ChannelID == channelID {
			sampleRate = ch.SampleRate
			break
		}
	}
	if sampleRate <= 0 {
		sampleRate = 512
	}

	// Convert time (microseconds) to sample index
	startIndex := uint64(float64(startTime) * sampleRate / 1e6)
	endIndex := uint64(float64(endTime) * sampleRate / 1e6)

	return r.ReadChannelByIndex(channelID, startIndex, endIndex)
}

// ReadChannelByIndex reads a channel for a specific sample index range [startIndex, endIndex).
func (r *Reader) ReadChannelByIndex(channelID uint16, startIndex, endIndex uint64) ([]int16, error) {
	// Binary search for starting block
	startBlockIdx := r.findBlockIndexByIndex(startIndex)
	if startBlockIdx < 0 {
		startBlockIdx = 0
	}

	var allSamples []int16
	var blockStartOffset uint64 // track offset within the result

	for i := startBlockIdx; i < len(r.blockEntries); i++ {
		entry := r.blockEntries[i]
		if entry.MinIndex >= endIndex {
			break
		}
		if entry.MaxIndex <= startIndex {
			continue
		}

		samples, err := r.readBlockChannel(entry.Offset, entry.Size, channelID)
		if err != nil {
			return nil, fmt.Errorf("read block %d: %w", i, err)
		}

		// Trim samples outside index range
		blockStart := uint64(entry.MinIndex)
		blockEnd := blockStart + uint64(len(samples))

		trimStart := uint64(0)
		if startIndex > blockStart {
			trimStart = startIndex - blockStart
		}
		trimEnd := uint64(len(samples))
		if endIndex < blockEnd {
			trimEnd = endIndex - blockStart
		}

		if trimStart < trimEnd && trimEnd <= uint64(len(samples)) {
			allSamples = append(allSamples, samples[trimStart:trimEnd]...)
		}
		blockStartOffset += uint64(len(samples))
	}

	return allSamples, nil
}

func (r *Reader) findBlockIndexByIndex(targetIndex uint64) int {
	left, right := 0, len(r.blockEntries)
	for left < right {
		mid := (left + right) / 2
		if r.blockEntries[mid].MaxIndex <= targetIndex {
			left = mid + 1
		} else {
			right = mid
		}
	}
	return left
}

func (r *Reader) readBlockChannel(blockOffset uint64, blockSize uint32, channelID uint16) ([]int16, error) {
	if blockOffset+uint64(blockSize) > uint64(len(r.data)) {
		return nil, fmt.Errorf("block out of bounds: offset=%d size=%d", blockOffset, blockSize)
	}
	blockData := r.data[blockOffset : blockOffset+uint64(blockSize)]

	// Parse block header
	var bh BlockHeader
	if err := bh.Deserialize(blockData[0:BlockHeaderSize]); err != nil {
		return nil, fmt.Errorf("parse block header: %w", err)
	}

	// Verify block CRC (header + chunks, excluding footer)
	footerStart := len(blockData) - 8
	blockBody := blockData[0:footerStart]
	blockCRC := crc32.ChecksumIEEE(blockBody)
	storedCRC := uint32(blockData[footerStart]) |
		uint32(blockData[footerStart+1])<<8 |
		uint32(blockData[footerStart+2])<<16 |
		uint32(blockData[footerStart+3])<<24
	if blockCRC != storedCRC {
		return nil, fmt.Errorf("block CRC mismatch")
	}

	// Find our channel's chunk
	offset := uint32(BlockHeaderSize)
	footerSize := uint32(8)
	for i := uint32(0); i < bh.NumChunks; i++ {
		if offset+ChunkHeaderSize > uint32(len(blockData))-footerSize {
			return nil, fmt.Errorf("chunk header truncated")
		}

		var ch ChunkHeader
		if err := ch.Deserialize(blockData[offset : offset+ChunkHeaderSize]); err != nil {
			return nil, fmt.Errorf("parse chunk header: %w", err)
		}

		chunkDataStart := offset + ChunkHeaderSize
		chunkDataEnd := chunkDataStart + ch.CompressedSize
		if chunkDataEnd > uint32(len(blockData))-footerSize {
			return nil, fmt.Errorf("chunk data truncated")
		}

		if ch.ChannelID == channelID {
			// Verify chunk CRC16: zero out CRC16 field before computing
			// (writer computed CRC with CRC16=0 in header)
			chunkCopy := make([]byte, chunkDataEnd-offset)
			copy(chunkCopy, blockData[offset:chunkDataEnd])
			chunkCopy[22] = 0 // CRC16 low byte
			chunkCopy[23] = 0 // CRC16 high byte
			computedCRC := uint16(crc32.ChecksumIEEE(chunkCopy) & 0xFFFF)
			if computedCRC != ch.ChunkCRC16 {
				return nil, fmt.Errorf("chunk CRC mismatch")
			}

			// Decompress
			compressed := blockData[chunkDataStart:chunkDataEnd]
			return r.decompressChunk(ch, compressed)
		}

		offset = chunkDataEnd
	}

	// Channel not in this block
	return []int16{}, nil
}

func (r *Reader) decompressChunk(header ChunkHeader, compressed []byte) ([]int16, error) {
	switch header.CompressAlgo {
	case common.CompressDeltaBitPack:
		return compress.DeltaBitPackDecompress(compressed, int(header.NumSamples))
	case common.CompressNone:
		// Raw int16 samples
		if len(compressed) != int(header.NumSamples)*2 {
			return nil, fmt.Errorf("raw size mismatch: expected %d, got %d", header.NumSamples*2, len(compressed))
		}
		samples := make([]int16, header.NumSamples)
		for i := 0; i < int(header.NumSamples); i++ {
			samples[i] = int16(compressed[i*2]) | int16(compressed[i*2+1])<<8
		}
		return samples, nil
	default:
		return nil, fmt.Errorf("unsupported compression algo: %d", header.CompressAlgo)
	}
}

// Close closes the reader
func (r *Reader) Close() error {
	readerLogger.Debug("closing sstable reader", "path", r.path)
	if r.useMmap && len(r.data) > 0 {
		if err := unmapFile(r.data); err != nil {
			readerLogger.Warn("unmap sstable failed", "path", r.path, "err", err)
		}
		r.data = nil
	}
	if r.file != nil {
		return r.file.Close()
	}
	return nil
}

// BlockCount returns number of blocks
func (r *Reader) BlockCount() int {
	return len(r.blockEntries)
}
