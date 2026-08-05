package sstable

import (
	"fmt"
	"hash/crc32"
	"os"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/logging"
	"github.com/eegdb/eegdb/pkg/sstable/blockseg"
)

var writerLogger = logging.L("sstable.writer")

// FileFlagTimeAlignedBlocks means BlockStartIndex stores a Study-relative
// microsecond window start. Chunk offsets remain in each channel's sample-index
// domain and are reconstructed using that channel's sample rate.
const FileFlagTimeAlignedBlocks uint8 = 1 << 0

// Writer writes SSTable files
type Writer struct {
	path             string
	file             *os.File
	header           FileHeader
	channels         []domain.ChannelDef
	blockEntries     []BlockIndexEntry
	channelEntries   []ChannelIndexEntry
	blockChannels    map[int][]uint16 // block index → channel IDs present
	blockCount       int
	firstBlockOffset int64
	currentOffset    int64
	blockCodec       eegcodec.BlockCodec
	lossyCodec       eegcodec.LossyCodec
	lossyParams      eegcodec.LossyParams
}

// NewWriter creates a new SSTable writer with best-effort block compression (import default).
func NewWriter(path string, blockDurationMs uint32) (*Writer, error) {
	return NewWriterWithCodec(path, blockDurationMs, eegcodec.BlockCodecBest)
}

// NewWriterWithCodec creates a writer using the given secondary block codec (LZ4/Zstd/Best).
func NewWriterWithCodec(path string, blockDurationMs uint32, codec eegcodec.BlockCodec) (*Writer, error) {
	return NewWriterWithCodecAndLossy(path, blockDurationMs, codec, eegcodec.LossyCodecNone)
}

// NewWriterWithCodecAndLossy creates a writer with optional transform-based lossy encoding (DWT/DCT/UV).
func NewWriterWithCodecAndLossy(path string, blockDurationMs uint32, codec eegcodec.BlockCodec, lossy eegcodec.LossyCodec) (*Writer, error) {
	return NewWriterWithCodecLossyParams(path, blockDurationMs, codec, lossy, eegcodec.DefaultLossyParams())
}

// NewWriterWithCodecLossyParams creates a writer with explicit lossy parameters (e.g. UVPrecision).
func NewWriterWithCodecLossyParams(path string, blockDurationMs uint32, codec eegcodec.BlockCodec, lossy eegcodec.LossyCodec, params eegcodec.LossyParams) (*Writer, error) {
	return newWriter(path, blockDurationMs, codec, lossy, params, false)
}

// NewTimeAlignedWriterWithCodec creates a writer whose blocks share a unified
// time axis across channels with different sample rates.
func NewTimeAlignedWriterWithCodec(path string, blockDurationMs uint32, codec eegcodec.BlockCodec) (*Writer, error) {
	return newWriter(path, blockDurationMs, codec, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams(), true)
}

// NewTimeAlignedWriterWithCodecLossyParams is the time-aligned counterpart of
// NewWriterWithCodecLossyParams.
func NewTimeAlignedWriterWithCodecLossyParams(path string, blockDurationMs uint32, codec eegcodec.BlockCodec, lossy eegcodec.LossyCodec, params eegcodec.LossyParams) (*Writer, error) {
	return newWriter(path, blockDurationMs, codec, lossy, params, true)
}

func newWriter(path string, blockDurationMs uint32, codec eegcodec.BlockCodec, lossy eegcodec.LossyCodec, params eegcodec.LossyParams, timeAligned bool) (*Writer, error) {
	writerLogger.Debug("creating sstable writer", "path", path)
	file, err := os.Create(path)
	if err != nil {
		writerLogger.Error("create sstable file failed", "path", path, "err", err)
		return nil, fmt.Errorf("create sstable file: %w", err)
	}

	if params == (eegcodec.LossyParams{}) {
		params = eegcodec.DefaultLossyParams()
	}
	w := &Writer{
		path:           path,
		file:           file,
		blockEntries:   make([]BlockIndexEntry, 0),
		channelEntries: make([]ChannelIndexEntry, 0),
		blockChannels:  make(map[int][]uint16),
		blockCodec:     codec,
		lossyCodec:     lossy,
		lossyParams:    params,
	}
	w.header.MinIndex = ^uint64(0) // sentinel: first block may start at sample index 0

	// Reserve space for header (will be rewritten at close)
	w.header.BlockDurationMs = blockDurationMs
	if w.header.BlockDurationMs == 0 {
		w.header.BlockDurationMs = domain.DefaultBlockDurationMs
	}
	copy(w.header.Magic[:], domain.SSTableMagic)
	w.header.Version = domain.SSTableVersion
	if timeAligned {
		w.header.Flags |= FileFlagTimeAlignedBlocks
	}

	headerBuf := w.header.Serialize()
	if _, err := file.Write(headerBuf); err != nil {
		file.Close()
		writerLogger.Error("write header failed", "path", path, "err", err)
		return nil, fmt.Errorf("write header: %w", err)
	}
	w.currentOffset = int64(len(headerBuf))

	return w, nil
}

// WriteChannelDirectory writes the channel definition directory
func (w *Writer) WriteChannelDirectory(channels []domain.ChannelDef) error {
	if w.channels != nil {
		return fmt.Errorf("channel directory already written")
	}
	w.channels = channels
	w.header.NumChannels = uint16(len(channels))
	w.header.ChannelDirOffset = uint64(w.currentOffset)

	for _, ch := range channels {
		data := SerializeChannelDef(ch)
		if _, err := w.file.Write(data); err != nil {
			writerLogger.Error("write channel def failed", "label", ch.Label, "err", err)
			return fmt.Errorf("write channel def: %w", err)
		}
		w.currentOffset += int64(len(data))
	}

	w.header.DataBlocksOffset = uint64(w.currentOffset)
	w.firstBlockOffset = w.currentOffset

	// Initialize channel index entries
	for _, ch := range channels {
		w.channelEntries = append(w.channelEntries, ChannelIndexEntry{
			ChannelID:     ch.ChannelID,
			FirstBlockIdx: 0,
			NumBlocks:     0,
			TotalSamples:  0,
			DataSize:      0,
		})
	}

	writerLogger.Debug("channel directory written", "channels", len(channels))
	return nil
}

// WriteBlock writes a data block with column chunks.
// startIndex is the starting sample index of the block.
func (w *Writer) WriteBlock(startIndex int64, chunks []domain.ColumnChunk) error {
	if w.channels == nil {
		return fmt.Errorf("channel directory must be written before blocks")
	}

	blockOffset := w.currentOffset
	numChunks := uint32(len(chunks))

	// Build dynamic chunk bitmap: supports 64/128/256+ channels.
	bitmapBytes := (len(w.channels) + 7) / 8
	chunkBitmap := make([]byte, bitmapBytes)
	for _, chunk := range chunks {
		bit := int(chunk.ChannelID)
		if bit < bitmapBytes*8 {
			chunkBitmap[bit/8] |= 1 << uint(bit%8)
		}
	}

	// Prepare block data (header + chunks [+ optional bundle] + footer)
	blockData := make([]byte, 0, 4096)

	blockBody, hasBundle, err := w.assembleBlockData(startIndex, chunks)
	if err != nil {
		writerLogger.Error("assemble block failed", "start_index", startIndex, "err", err)
		return fmt.Errorf("assemble block: %w", err)
	}

	blockHeader := BlockHeader{
		BlockStartIndex:  startIndex,
		BlockDurationMs:  w.header.BlockDurationMs,
		NumChunks:        numChunks,
		ChunkBitmapBytes: uint16(len(chunkBitmap)),
		BlockDataSize:    uint32(len(blockBody)),
	}
	if hasBundle {
		blockHeader.Reserved2 = blockFlagHasBundle
	}

	// Serialize block header + body (bitmap, chunks, optional bundle)
	blockData = append(blockData, blockHeader.Serialize()...)
	blockData = append(blockData, blockBody...)

	// Block footer: CRC32 + padding
	blockCRC := crc32.ChecksumIEEE(blockData)
	footerBuf := make([]byte, 8)
	writeUint32(footerBuf[0:4], blockCRC)
	// Padding already zero
	blockData = append(blockData, footerBuf...)

	// Write block
	if _, err := w.file.Write(blockData); err != nil {
		writerLogger.Error("write block failed", "start_index", startIndex, "err", err)
		return fmt.Errorf("write block: %w", err)
	}

	blockSize := len(blockData)
	w.currentOffset += int64(blockSize)

	// Compute the per-channel sample-index coverage of this block. For
	// time-aligned files the physical block key is time, not a sample index.
	minIndex := ^uint64(0)
	var maxIndex uint64
	for _, chunk := range chunks {
		if n := domain.ColumnChunkCount(chunk); n > 0 {
			if chunk.StartIndex < minIndex {
				minIndex = chunk.StartIndex
			}
			chunkEnd := chunk.StartIndex + uint64(n)
			if chunkEnd > maxIndex {
				maxIndex = chunkEnd
			}
		}
	}

	// Record block index entry
	w.blockEntries = append(w.blockEntries, BlockIndexEntry{
		MinIndex: minIndex,
		MaxIndex: maxIndex,
		Offset:   uint64(blockOffset),
		Size:     uint32(blockSize),
	})

	blockChIDs := make([]uint16, 0, len(chunks))
	for _, chunk := range chunks {
		blockChIDs = append(blockChIDs, chunk.ChannelID)
	}
	w.blockChannels[w.blockCount] = blockChIDs

	// Update channel index entries
	for _, chunk := range chunks {
		for i := range w.channelEntries {
			if w.channelEntries[i].ChannelID == chunk.ChannelID {
				if w.channelEntries[i].NumBlocks == 0 {
					w.channelEntries[i].FirstBlockIdx = uint32(w.blockCount)
					w.channelEntries[i].MinIndex = chunk.StartIndex
				}
				w.channelEntries[i].NumBlocks++
				w.channelEntries[i].TotalSamples += uint64(domain.ColumnChunkCount(chunk))
				chunkEnd := chunk.StartIndex + uint64(domain.ColumnChunkCount(chunk))
				if chunkEnd > w.channelEntries[i].MaxIndex {
					w.channelEntries[i].MaxIndex = chunkEnd
				}
				// DataSize will be updated later with actual compressed size
				break
			}
		}
	}

	w.blockCount++

	// Update file header min/max index
	if minIndex < w.header.MinIndex {
		w.header.MinIndex = minIndex
	}
	if maxIndex > w.header.MaxIndex {
		w.header.MaxIndex = maxIndex
	}

	writerLogger.Debug("block written", "start_index", startIndex, "chunks", numChunks, "size", blockSize)
	return nil
}

func (w *Writer) encodeChunk(chunk domain.ColumnChunk, blockStartIndex int64) ([]byte, []byte, error) {
	compressed, algo, numSamples, uncompressedSize, err := encodeChunkPayload(
		chunk, w.blockCodec, w.sampleRateForChannel(chunk.ChannelID), w.unitForChannel(chunk.ChannelID), w.lossyCodec, w.lossyParams,
	)
	if err != nil {
		return nil, nil, err
	}

	// Store the chunk's start offset relative to the block start so multi-rate
	// or sparse-index files can reconstruct the per-chunk StartIndex on read.
	chunkStartOffset, err := w.chunkStartOffset(chunk, blockStartIndex)
	if err != nil {
		return nil, nil, err
	}

	header := ChunkHeader{
		ChannelID:         chunk.ChannelID,
		DataType:          chunk.DataType,
		CompressAlgo:      algo,
		NumSamples:        numSamples,
		CompressedSize:    uint32(len(compressed)),
		UncompressedSize:  uncompressedSize,
		SampleStartOffset: chunkStartOffset,
		TimestampEncoding: 0, // implicit timestamps
	}

	// Compute CRC16 of header + data
	data := append(header.Serialize(), compressed...)
	header.ChunkCRC16 = uint16(crc32.ChecksumIEEE(data) & 0xFFFF)

	return header.Serialize(), compressed, nil
}

func (w *Writer) chunkStartOffset(chunk domain.ColumnChunk, blockStart int64) (uint32, error) {
	if blockStart < 0 {
		return 0, fmt.Errorf("negative block start: %d", blockStart)
	}
	base := uint64(blockStart)
	if w.header.Flags&FileFlagTimeAlignedBlocks == 0 {
		// Preserve the legacy format's behavior: callers historically used either
		// a sample index or an absolute timestamp as the physical block key. When
		// the chunk index preceded that key, the encoded offset was simply zero.
		if chunk.StartIndex < base {
			return 0, nil
		}
		return uint32(chunk.StartIndex - base), nil
	}
	base = blockseg.FirstSampleAtOrAfterTime(uint64(blockStart), w.sampleRateForChannel(chunk.ChannelID))
	if chunk.StartIndex < base {
		return 0, fmt.Errorf("chunk %d starts before block base %d", chunk.ChannelID, base)
	}
	offset := chunk.StartIndex - base
	if offset > uint64(^uint32(0)) {
		return 0, fmt.Errorf("chunk %d start offset %d exceeds uint32", chunk.ChannelID, offset)
	}
	return uint32(offset), nil
}

func (w *Writer) sampleRateForChannel(channelID uint16) float64 {
	for _, ch := range w.channels {
		if ch.ChannelID == channelID {
			return ch.SampleRate
		}
	}
	return 0
}

func (w *Writer) unitForChannel(channelID uint16) string {
	for _, ch := range w.channels {
		if ch.ChannelID == channelID {
			return ch.Unit
		}
	}
	return "uV"
}

// Close finalizes the SSTable file by writing indexes and footer
func (w *Writer) Close() error {
	defer logging.StartTimer(writerLogger, "finalize", "path", w.path)()
	if w.file == nil {
		return nil
	}

	writerLogger.Debug("finalizing sstable", "path", w.path, "blocks", w.blockCount)

	// Write Block Index
	blockIndexOffset := w.currentOffset
	for _, entry := range w.blockEntries {
		if _, err := w.file.Write(entry.Serialize()); err != nil {
			writerLogger.Error("write block index failed", "err", err)
			return fmt.Errorf("write block index: %w", err)
		}
		w.currentOffset += BlockIndexEntrySize
	}

	// Write Channel Index
	channelIndexOffset := w.currentOffset
	for _, entry := range w.channelEntries {
		if _, err := w.file.Write(entry.Serialize()); err != nil {
			writerLogger.Error("write channel index failed", "err", err)
			return fmt.Errorf("write channel index: %w", err)
		}
		w.currentOffset += ChannelIndexEntrySize
	}

	// Write per-channel Bloom filters
	bloomOffset := uint64(0)
	bloomTable := buildChannelBloomTable(w.blockEntries, w.channelEntries, w.blockChannels)
	if bloomData := serializeChannelBloomTable(bloomTable); len(bloomData) > 0 {
		bloomOffset = uint64(w.currentOffset)
		if _, err := w.file.Write(bloomData); err != nil {
			writerLogger.Error("write bloom filters failed", "err", err)
			return fmt.Errorf("write bloom filters: %w", err)
		}
		w.currentOffset += int64(len(bloomData))
	}

	// Write Footer
	footer := FileFooter{
		BlockIndexOffset:   uint64(blockIndexOffset),
		ChannelIndexOffset: uint64(channelIndexOffset),
		EventIndexOffset:   0,
		BloomFilterOffset:  bloomOffset,
	}
	if _, err := w.file.Write(footer.Serialize()); err != nil {
		writerLogger.Error("write footer failed", "err", err)
		return fmt.Errorf("write footer: %w", err)
	}

	// Update and rewrite header
	w.header.NumBlocks = uint32(len(w.blockEntries))
	w.header.HeaderCRC32 = w.header.ComputeCRC()

	if _, err := w.file.Seek(0, 0); err != nil {
		writerLogger.Error("seek to header failed", "err", err)
		return fmt.Errorf("seek to header: %w", err)
	}
	if _, err := w.file.Write(w.header.Serialize()); err != nil {
		writerLogger.Error("rewrite header failed", "err", err)
		return fmt.Errorf("rewrite header: %w", err)
	}

	if err := w.file.Sync(); err != nil {
		writerLogger.Error("sync file failed", "path", w.path, "err", err)
		return fmt.Errorf("sync file: %w", err)
	}

	writerLogger.Info("sstable finalized", "path", w.path, "blocks", w.blockCount, "channels", len(w.channels), "size", w.currentOffset)
	return w.file.Close()
}

// Path returns the file path
func (w *Writer) Path() string {
	return w.path
}

// BlockCount returns number of blocks written
func (w *Writer) BlockCount() int {
	return w.blockCount
}

// EstimatedSize returns bytes written so far, excluding final indexes/footer.
func (w *Writer) EstimatedSize() int64 {
	return w.currentOffset
}

func writeUint32(buf []byte, v uint32) {
	buf[0] = byte(v)
	buf[1] = byte(v >> 8)
	buf[2] = byte(v >> 16)
	buf[3] = byte(v >> 24)
}
