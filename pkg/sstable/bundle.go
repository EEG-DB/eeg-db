package sstable

import (
	"fmt"
	"hash/crc32"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/domain"
)

const blockFlagHasBundle uint32 = 1

func bundleCodecEnabled(codec eegcodec.BlockCodec) bool {
	return codec == eegcodec.BlockCodecBest || codec == eegcodec.BlockCodecFLAC
}

type encodedChunkResult struct {
	chunk      domain.ColumnChunk
	header     []byte
	data       []byte
	algo       uint8
	totalBytes int
}

func (w *Writer) encodeChunksSeparate(windowStartOffsetUS int64, chunks []domain.ColumnChunk) ([]encodedChunkResult, error) {
	out := make([]encodedChunkResult, len(chunks))
	for i, chunk := range chunks {
		hdr, data, err := w.encodeChunk(chunk, windowStartOffsetUS)
		if err != nil {
			return nil, err
		}
		out[i] = encodedChunkResult{
			chunk:      chunk,
			header:     hdr,
			data:       data,
			algo:       hdr[3],
			totalBytes: len(hdr) + len(data),
		}
	}
	return out, nil
}

func bundleEligibleIndices(chunks []domain.ColumnChunk, channels []domain.ChannelDef) []int {
	if len(chunks) < 2 {
		return nil
	}
	var indices []int
	var refType uint8
	var refCount int
	var refStart uint64
	var refRate float64

	for i, ch := range chunks {
		if ch.DataType != domain.DataTypeADC_RAW_INT16 && ch.DataType != domain.DataTypeADC_RAW_INT24 {
			continue
		}
		n := domain.ColumnChunkCount(ch)
		if n == 0 {
			continue
		}
		rate := sampleRateForChannelDef(channels, ch.ChannelID)
		if len(indices) == 0 {
			refType = ch.DataType
			refCount = n
			refStart = ch.StartIndex
			refRate = rate
			indices = append(indices, i)
			continue
		}
		if ch.DataType != refType || n != refCount || ch.StartIndex != refStart || rate != refRate {
			continue
		}
		indices = append(indices, i)
	}
	if len(indices) < 2 {
		return nil
	}
	return indices
}

func sampleRateForChannelDef(channels []domain.ChannelDef, channelID uint16) float64 {
	for _, ch := range channels {
		if ch.ChannelID == channelID {
			return ch.SampleRate
		}
	}
	return 0
}

func (w *Writer) tryBuildMCFB(indices []int, chunks []domain.ColumnChunk) ([]byte, []uint16, uint8, error) {
	if len(indices) < 2 {
		return nil, nil, 0, fmt.Errorf("bundle: need >=2 channels")
	}
	ref := chunks[indices[0]]
	dataType := ref.DataType
	rate := w.sampleRateForChannel(ref.ChannelID)

	ids := make([]uint16, len(indices))
	switch dataType {
	case domain.DataTypeADC_RAW_INT16:
		chData := make([][]int16, len(indices))
		for j, idx := range indices {
			ch := chunks[idx]
			ids[j] = ch.ChannelID
			chData[j] = append([]int16(nil), ch.Samples...)
		}
		blob, err := eegcodec.EncodeMCFBInt16(chData, ids, rate)
		return blob, ids, dataType, err
	case domain.DataTypeADC_RAW_INT24:
		chData := make([][]int32, len(indices))
		for j, idx := range indices {
			ch := chunks[idx]
			ids[j] = ch.ChannelID
			chData[j] = append([]int32(nil), ch.Samples24...)
		}
		blob, err := eegcodec.EncodeMCFBInt24(chData, ids, rate)
		return blob, ids, dataType, err
	default:
		return nil, nil, 0, fmt.Errorf("bundle: unsupported data type %d", dataType)
	}
}

func (w *Writer) tryBuildMCRice(indices []int, chunks []domain.ColumnChunk) ([]byte, []uint16, uint8, error) {
	if len(indices) < 2 {
		return nil, nil, 0, fmt.Errorf("bundle: need >=2 channels")
	}
	ref := chunks[indices[0]]
	dataType := ref.DataType
	rate := w.sampleRateForChannel(ref.ChannelID)

	ids := make([]uint16, len(indices))
	switch dataType {
	case domain.DataTypeADC_RAW_INT16:
		chData := make([][]int16, len(indices))
		for j, idx := range indices {
			ch := chunks[idx]
			ids[j] = ch.ChannelID
			chData[j] = append([]int16(nil), ch.Samples...)
		}
		blob, err := eegcodec.EncodeMCRiceInt16(chData, ids, rate)
		return blob, ids, dataType, err
	case domain.DataTypeADC_RAW_INT24:
		chData := make([][]int32, len(indices))
		for j, idx := range indices {
			ch := chunks[idx]
			ids[j] = ch.ChannelID
			chData[j] = append([]int32(nil), ch.Samples24...)
		}
		blob, err := eegcodec.EncodeMCRiceInt24(chData, ids, rate)
		return blob, ids, dataType, err
	default:
		return nil, nil, 0, fmt.Errorf("bundle: unsupported data type %d", dataType)
	}
}

func (w *Writer) tryBuildGraphRice(indices []int, chunks []domain.ColumnChunk) ([]byte, []uint16, uint8, error) {
	if len(indices) < 2 {
		return nil, nil, 0, fmt.Errorf("bundle: need >=2 channels")
	}
	ref := chunks[indices[0]]
	dataType := ref.DataType
	rate := w.sampleRateForChannel(ref.ChannelID)

	ids := make([]uint16, len(indices))
	switch dataType {
	case domain.DataTypeADC_RAW_INT16:
		chData := make([][]int16, len(indices))
		for j, idx := range indices {
			ch := chunks[idx]
			ids[j] = ch.ChannelID
			chData[j] = append([]int16(nil), ch.Samples...)
		}
		blob, err := eegcodec.EncodeGraphRiceInt16(chData, ids, rate)
		return blob, ids, dataType, err
	case domain.DataTypeADC_RAW_INT24:
		chData := make([][]int32, len(indices))
		for j, idx := range indices {
			ch := chunks[idx]
			ids[j] = ch.ChannelID
			chData[j] = append([]int32(nil), ch.Samples24...)
		}
		blob, err := eegcodec.EncodeGraphRiceInt24(chData, ids, rate)
		return blob, ids, dataType, err
	default:
		return nil, nil, 0, fmt.Errorf("bundle: unsupported data type %d", dataType)
	}
}

func (w *Writer) tryBuildGraphZstd(indices []int, chunks []domain.ColumnChunk) ([]byte, []uint16, uint8, error) {
	if len(indices) < 2 {
		return nil, nil, 0, fmt.Errorf("bundle: need >=2 channels")
	}
	ref := chunks[indices[0]]
	dataType := ref.DataType
	rate := w.sampleRateForChannel(ref.ChannelID)
	ids := make([]uint16, len(indices))
	switch dataType {
	case domain.DataTypeADC_RAW_INT16:
		chData := make([][]int16, len(indices))
		for j, idx := range indices {
			ids[j] = chunks[idx].ChannelID
			chData[j] = chunks[idx].Samples
		}
		blob, err := eegcodec.EncodeGraphZstdInt16(chData, ids, rate)
		return blob, ids, dataType, err
	case domain.DataTypeADC_RAW_INT24:
		chData := make([][]int32, len(indices))
		for j, idx := range indices {
			ids[j] = chunks[idx].ChannelID
			chData[j] = chunks[idx].Samples24
		}
		blob, err := eegcodec.EncodeGraphZstdInt24(chData, ids, rate)
		return blob, ids, dataType, err
	default:
		return nil, nil, 0, fmt.Errorf("bundle: unsupported data type %d", dataType)
	}
}

type bundleCandidate struct {
	payload []byte
	ids     []uint16
	algo    uint8
}

func (w *Writer) assembleBlockData(windowStartOffsetUS int64, chunks []domain.ColumnChunk) ([]byte, bool, error) {
	separate, err := w.encodeChunksSeparate(windowStartOffsetUS, chunks)
	if err != nil {
		return nil, false, err
	}

	separateTotal := 0
	for _, ec := range separate {
		separateTotal += ec.totalBytes
	}

	bundleIdx := bundleEligibleIndices(chunks, w.channels)
	useBundle := false
	var bundlePayload []byte
	var selectedBundleAlgo uint8
	bundleMember := map[int]int{} // chunk index -> bundle channel index

	if w.lossyCodec == eegcodec.LossyCodecNone && bundleCodecEnabled(w.blockCodec) && len(bundleIdx) >= 2 {
		var candidates []bundleCandidate
		if payload, ids, _, err := w.tryBuildMCFB(bundleIdx, chunks); err == nil {
			candidates = append(candidates, bundleCandidate{payload: payload, ids: ids, algo: domain.CompressMultiChannelFLAC})
		}
		if w.blockCodec == eegcodec.BlockCodecBest {
			if payload, ids, _, err := w.tryBuildGraphZstd(bundleIdx, chunks); err == nil {
				candidates = append(candidates, bundleCandidate{payload: payload, ids: ids, algo: domain.CompressGraphZstd})
			}
			if payload, ids, _, err := w.tryBuildMCRice(bundleIdx, chunks); err == nil {
				candidates = append(candidates, bundleCandidate{payload: payload, ids: ids, algo: domain.CompressMultiChannelRice})
			}
			if payload, ids, _, err := w.tryBuildGraphRice(bundleIdx, chunks); err == nil {
				candidates = append(candidates, bundleCandidate{payload: payload, ids: ids, algo: domain.CompressGraphRice})
			}
		}
		bestBundleTotal := separateTotal
		var bestCandidate *bundleCandidate
		for _, cand := range candidates {
			bundleTotal := len(cand.payload)
			for i, ec := range separate {
				if _, ok := indexOfBundleMember(bundleIdx, i); ok {
					bundleTotal += ChunkHeaderSize + eegcodec.BundleChannelDescSize
				} else {
					bundleTotal += ec.totalBytes
				}
			}
			if bundleTotal < bestBundleTotal {
				bestBundleTotal = bundleTotal
				c := cand
				bestCandidate = &c
			}
		}
		if bestCandidate != nil {
			useBundle = true
			bundlePayload = bestCandidate.payload
			selectedBundleAlgo = bestCandidate.algo
			for j, chunkIdx := range bundleIdx {
				bundleMember[chunkIdx] = j
				_ = bestCandidate.ids[j]
			}
		}
	}

	// Build block body without header/footer.
	bitmapBytes := (len(w.channels) + 7) / 8
	chunkBitmap := make([]byte, bitmapBytes)
	for _, chunk := range chunks {
		bit := int(chunk.ChannelID)
		if bit < bitmapBytes*8 {
			chunkBitmap[bit/8] |= 1 << uint(bit%8)
		}
	}

	body := make([]byte, 0, separateTotal+len(bundlePayload)+256)
	body = append(body, chunkBitmap...)

	bundleOffset := uint32(0)
	if useBundle {
		bundleOffset = uint32(BlockHeaderSize + bitmapBytes)
		for i, ec := range separate {
			if _, ok := bundleMember[i]; ok {
				bundleOffset += uint32(ChunkHeaderSize + eegcodec.BundleChannelDescSize)
			} else {
				bundleOffset += uint32(ec.totalBytes)
			}
		}
	}

	for i, ec := range separate {
		if !useBundle {
			body = append(body, ec.header...)
			body = append(body, ec.data...)
			continue
		}
		if bIdx, ok := bundleMember[i]; ok {
			hdr, desc, err := w.encodeBundleRefChunk(ec.chunk, windowStartOffsetUS, bIdx, bundleOffset, selectedBundleAlgo)
			if err != nil {
				return nil, false, err
			}
			body = append(body, hdr...)
			body = append(body, desc...)
		} else {
			body = append(body, ec.header...)
			body = append(body, ec.data...)
		}
	}
	if useBundle {
		body = append(body, bundlePayload...)
	}

	return body, useBundle, nil
}

func indexOfBundleMember(indices []int, chunkIdx int) (int, bool) {
	for j, idx := range indices {
		if idx == chunkIdx {
			return j, true
		}
	}
	return 0, false
}

func (w *Writer) encodeBundleRefChunk(chunk domain.ColumnChunk, windowStartOffsetUS int64, bundleChannelIndex int, bundleOffset uint32, algo uint8) ([]byte, []byte, error) {
	numSamples := uint32(domain.ColumnChunkCount(chunk))
	var uncompressed uint32
	switch chunk.DataType {
	case domain.DataTypeADC_RAW_INT16:
		uncompressed = numSamples * 2
	case domain.DataTypeADC_RAW_INT24:
		uncompressed = numSamples * 3
	default:
		return nil, nil, fmt.Errorf("bundle ref: unsupported data type %d", chunk.DataType)
	}
	sampleStartOffsetInWindow, err := w.sampleStartOffsetInWindow(chunk, windowStartOffsetUS)
	if err != nil {
		return nil, nil, err
	}
	desc := eegcodec.SerializeBundleChannelDesc(eegcodec.BundleChannelDesc{
		ChannelIndex:     uint16(bundleChannelIndex),
		BundleDataOffset: bundleOffset,
	})
	header := ChunkHeader{
		ChannelID:                 chunk.ChannelID,
		DataType:                  chunk.DataType,
		CompressAlgo:              algo,
		NumSamples:                numSamples,
		CompressedSize:            uint32(len(desc)),
		UncompressedSize:          uncompressed,
		SampleStartOffsetInWindow: sampleStartOffsetInWindow,
		TimestampEncoding:         0,
	}
	data := append(header.Serialize(), desc...)
	header.ChunkCRC16 = uint16(crc32.ChecksumIEEE(data) & 0xFFFF)
	return header.Serialize(), desc, nil
}

func blockHasBundle(hdr BlockHeader) bool {
	return hdr.Reserved2&blockFlagHasBundle != 0
}

func extractBlockBundle(blockData []byte, hdr BlockHeader) ([]byte, int, error) {
	if !blockHasBundle(hdr) {
		return nil, 0, nil
	}
	footerStart := len(blockData) - 8
	if footerStart < BlockHeaderSize {
		return nil, 0, fmt.Errorf("bundle: block too short")
	}
	// Walk chunks to find end of chunk region.
	offset := BlockHeaderSize + int(hdr.ChunkBitmapBytes)
	for i := uint32(0); i < hdr.NumChunks; i++ {
		if offset+ChunkHeaderSize > footerStart {
			return nil, 0, fmt.Errorf("bundle: chunk header truncated")
		}
		var ch ChunkHeader
		if err := ch.Deserialize(blockData[offset : offset+ChunkHeaderSize]); err != nil {
			return nil, 0, err
		}
		offset += ChunkHeaderSize + int(ch.CompressedSize)
	}
	if offset >= footerStart {
		return nil, 0, fmt.Errorf("bundle: missing payload")
	}
	bundle := blockData[offset:footerStart]
	if _, err := eegcodec.ParseMCFB(bundle); err != nil {
		if _, riceErr := eegcodec.ParseMCRice(bundle); riceErr != nil {
			if _, graphErr := eegcodec.ParseGraphRice(bundle); graphErr != nil {
				if _, zstdErr := eegcodec.ParseGraphZstd(bundle); zstdErr != nil {
					return nil, 0, fmt.Errorf("bundle: unsupported or invalid payload: mcfb=%v mcrb=%v grrb=%v gzrb=%v", err, riceErr, graphErr, zstdErr)
				}
			}
		}
	}
	return bundle, offset, nil
}
