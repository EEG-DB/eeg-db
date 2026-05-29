package sstable

import (
	"fmt"
	"hash/crc32"
	"os"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/compress"
)

var writerLogger = common.L("sstable.writer")

// Writer writes SSTable files
type Writer struct {
	path           string
	file           *os.File
	header         FileHeader
	channels       []common.ChannelDef
	blockEntries   []BlockIndexEntry
	channelEntries []ChannelIndexEntry
	blockCount     int
	firstBlockOffset int64
	currentOffset  int64
}

// NewWriter creates a new SSTable writer
func NewWriter(path string, blockDurationMs uint32) (*Writer, error) {
	writerLogger.Debug("creating sstable writer", "path", path)
	file, err := os.Create(path)
	if err != nil {
		writerLogger.Error("create sstable file failed", "path", path, "err", err)
		return nil, fmt.Errorf("create sstable file: %w", err)
	}

	w := &Writer{
		path:           path,
		file:           file,
		blockEntries:   make([]BlockIndexEntry, 0),
		channelEntries: make([]ChannelIndexEntry, 0),
	}

	// Reserve space for header (will be rewritten at close)
	w.header.BlockDurationMs = blockDurationMs
	if w.header.BlockDurationMs == 0 {
		w.header.BlockDurationMs = common.DefaultBlockDurationMs
	}
	copy(w.header.Magic[:], common.SSTableMagic)
	w.header.Version = common.SSTableVersion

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
func (w *Writer) WriteChannelDirectory(channels []common.ChannelDef) error {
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
// For V2 files, startIndex is the starting sample index of the block.
func (w *Writer) WriteBlock(startIndex int64, chunks []common.ColumnChunk) error {
	if w.channels == nil {
		return fmt.Errorf("channel directory must be written before blocks")
	}

	blockOffset := w.currentOffset
	numChunks := uint32(len(chunks))

	// Build chunk mask bitmap
	var chunkMask uint64
	for _, chunk := range chunks {
		if chunk.ChannelID < 64 {
			chunkMask |= 1 << chunk.ChannelID
		}
	}

	// Prepare block data (header + chunks + footer)
	blockData := make([]byte, 0, 4096)

	// We need to compute block data size first, so build chunks first
	chunkData := make([][]byte, len(chunks))
	var totalChunkSize int

	for i, chunk := range chunks {
		header, data, err := w.encodeChunk(chunk)
		if err != nil {
			writerLogger.Error("encode chunk failed", "channel_id", chunk.ChannelID, "err", err)
			return fmt.Errorf("encode chunk %d: %w", i, err)
		}
		chunkData[i] = append(header, data...)
		totalChunkSize += len(chunkData[i])
	}

	blockHeader := BlockHeader{
		BlockStartIndex: startIndex,
		BlockDurationMs: w.header.BlockDurationMs,
		NumChunks:       numChunks,
		ChunkMaskBitmap: chunkMask,
		BlockDataSize:   uint32(BlockHeaderSize + totalChunkSize + 8), // +8 for footer
	}

	// Serialize block header
	blockData = append(blockData, blockHeader.Serialize()...)

	// Append chunks
	for _, cd := range chunkData {
		blockData = append(blockData, cd...)
	}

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

	// Compute max sample index in this block
	var maxIndex uint64
	for _, chunk := range chunks {
		if len(chunk.Samples) > 0 {
			chunkEnd := chunk.StartIndex + uint64(len(chunk.Samples))
			if chunkEnd > maxIndex {
				maxIndex = chunkEnd
			}
		}
	}

	// Record block index entry
	w.blockEntries = append(w.blockEntries, BlockIndexEntry{
		MinIndex: uint64(startIndex),
		MaxIndex: maxIndex,
		Offset:   uint64(blockOffset),
		Size:     uint32(blockSize),
	})

	// Update channel index entries
	for _, chunk := range chunks {
		for i := range w.channelEntries {
			if w.channelEntries[i].ChannelID == chunk.ChannelID {
				if w.channelEntries[i].NumBlocks == 0 {
					w.channelEntries[i].FirstBlockIdx = uint16(w.blockCount)
					w.channelEntries[i].MinIndex = uint32(chunk.StartIndex)
				}
				w.channelEntries[i].NumBlocks++
				w.channelEntries[i].TotalSamples += uint64(len(chunk.Samples))
				chunkEnd := uint32(chunk.StartIndex + uint64(len(chunk.Samples)))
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
	blockStartIdx := uint64(startIndex)
	if w.header.MinIndex == 0 || blockStartIdx < w.header.MinIndex {
		w.header.MinIndex = blockStartIdx
	}
	if maxIndex > w.header.MaxIndex {
		w.header.MaxIndex = maxIndex
	}

	writerLogger.Debug("block written", "start_index", startIndex, "chunks", numChunks, "size", blockSize)
	return nil
}

func (w *Writer) encodeChunk(chunk common.ColumnChunk) ([]byte, []byte, error) {
	var compressed []byte
	var algo uint8
	var err error

	switch chunk.DataType {
	case common.DataTypeADC_RAW_INT16:
		if len(chunk.Samples) == 0 {
			return nil, nil, fmt.Errorf("empty samples for chunk %d", chunk.ChannelID)
		}
		compressed, err = compress.DeltaBitPackCompress(chunk.Samples)
		if err != nil {
			return nil, nil, fmt.Errorf("compress chunk: %w", err)
		}
		algo = common.CompressDeltaBitPack
	default:
		return nil, nil, fmt.Errorf("unsupported data type: %d", chunk.DataType)
	}

	header := ChunkHeader{
		ChannelID:        chunk.ChannelID,
		DataType:         chunk.DataType,
		CompressAlgo:     algo,
		NumSamples:       uint32(len(chunk.Samples)),
		CompressedSize:   uint32(len(compressed)),
		UncompressedSize: uint32(len(chunk.Samples) * 2), // int16 = 2 bytes
		TimestampSize:    0,
		Reserved:         0,
	}

	// Compute CRC16 of header + data
	data := append(header.Serialize(), compressed...)
	header.ChunkCRC16 = uint16(crc32.ChecksumIEEE(data) & 0xFFFF)

	return header.Serialize(), compressed, nil
}

// Close finalizes the SSTable file by writing indexes and footer
func (w *Writer) Close() error {
	defer common.StartTimer(writerLogger, "finalize", "path", w.path)()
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

	// Write Footer
	footer := FileFooter{
		BlockIndexOffset:   uint64(blockIndexOffset),
		ChannelIndexOffset: uint64(channelIndexOffset),
		EventIndexOffset:   0, // P0: no events
		BloomFilterOffset:  0, // P0: no bloom filter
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

func writeUint32(buf []byte, v uint32) {
	buf[0] = byte(v)
	buf[1] = byte(v >> 8)
	buf[2] = byte(v >> 16)
	buf[3] = byte(v >> 24)
}
