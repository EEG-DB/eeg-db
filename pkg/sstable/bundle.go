package sstable

import (
	"fmt"
	"hash/crc32"
	"math"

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

type bundleGroupKey struct {
	dataType uint8
	count    int
	start    uint64
	rateBits uint64
}

// bundleEligibleGroups returns every aligned sampling cohort, rather than only
// the cohort matching the first signal. This lets EEG/EOG/status channels with
// different rates form independent bundles inside the same physical block.
func bundleEligibleGroups(chunks []domain.ColumnChunk, channels []domain.ChannelDef) [][]int {
	groups := make(map[bundleGroupKey][]int)
	order := make([]bundleGroupKey, 0)
	for index, chunk := range chunks {
		if chunk.DataType != domain.DataTypeADC_RAW_INT16 && chunk.DataType != domain.DataTypeADC_RAW_INT24 {
			continue
		}
		count := domain.ColumnChunkCount(chunk)
		if count == 0 {
			continue
		}
		key := bundleGroupKey{
			dataType: chunk.DataType,
			count:    count,
			start:    chunk.StartIndex,
			rateBits: math.Float64bits(sampleRateForChannelDef(channels, chunk.ChannelID)),
		}
		if _, exists := groups[key]; !exists {
			order = append(order, key)
		}
		groups[key] = append(groups[key], index)
	}
	out := make([][]int, 0, len(order))
	for _, key := range order {
		if len(groups[key]) >= 2 {
			out = append(out, groups[key])
		}
	}
	return out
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

type bundleCandidate struct {
	payload []byte
	ids     []uint16
	algo    uint8
}

type selectedBundle struct {
	payload []byte
	algo    uint8
	members []int
}

type bundleMemberRef struct {
	bundleIndex int
	memberIndex int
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

	var bundles []selectedBundle
	bundleMembers := make(map[int]bundleMemberRef)
	if w.lossyCodec == eegcodec.LossyCodecNone && bundleCodecEnabled(w.blockCodec) {
		for _, group := range bundleEligibleGroups(chunks, w.channels) {
			choiceKey := makeBundleChoiceKey(group, chunks, w.channels)
			profile := profileBundle(group, chunks)
			choice, known := w.smartBundles[choiceKey]
			explore := w.blockCodec != eegcodec.BlockCodecBest || !known ||
				choice.uses%smartExploreInterval == 0 || profileDrifted(choice.profile, profile)
			candidates := make([]bundleCandidate, 0, 3)
			if explore || choice.algo == domain.CompressMultiChannelFLAC {
				if payload, ids, _, err := w.tryBuildMCFB(group, chunks); err == nil {
					candidates = append(candidates, bundleCandidate{payload: payload, ids: ids, algo: domain.CompressMultiChannelFLAC})
				}
			}
			if w.blockCodec == eegcodec.BlockCodecBest {
				if explore || choice.algo == domain.CompressMultiChannelRice {
					if payload, ids, _, err := w.tryBuildMCRice(group, chunks); err == nil {
						candidates = append(candidates, bundleCandidate{payload: payload, ids: ids, algo: domain.CompressMultiChannelRice})
					}
				}
				if explore || choice.algo == domain.CompressGraphRice {
					if payload, ids, _, err := w.tryBuildGraphRice(group, chunks); err == nil {
						candidates = append(candidates, bundleCandidate{payload: payload, ids: ids, algo: domain.CompressGraphRice})
					}
				}
			}
			separateGroupBytes := 0
			for _, index := range group {
				separateGroupBytes += separate[index].totalBytes
			}
			bestBytes := separateGroupBytes
			var best *bundleCandidate
			for _, candidate := range candidates {
				candidateBytes := len(candidate.payload) + len(group)*(ChunkHeaderSize+eegcodec.BundleChannelDescSize)
				if candidateBytes < bestBytes {
					bestBytes = candidateBytes
					copy := candidate
					best = &copy
				}
			}
			if best != nil {
				bundleIndex := len(bundles)
				bundles = append(bundles, selectedBundle{payload: best.payload, algo: best.algo, members: group})
				for memberIndex, chunkIndex := range group {
					bundleMembers[chunkIndex] = bundleMemberRef{bundleIndex: bundleIndex, memberIndex: memberIndex}
				}
			}
			choice.uses++
			winner := uint8(0)
			if best != nil {
				winner = best.algo
			}
			if explore || !known || winner != choice.algo {
				choice.algo = winner
				choice.profile = profile
			} else {
				choice.profile = blendProfile(choice.profile, profile)
			}
			w.smartBundles[choiceKey] = choice
		}
	}
	useBundle := len(bundles) > 0

	// Build block body without header/footer.
	bitmapBytes := (len(w.channels) + 7) / 8
	chunkBitmap := make([]byte, bitmapBytes)
	for _, chunk := range chunks {
		bit := int(chunk.ChannelID)
		if bit < bitmapBytes*8 {
			chunkBitmap[bit/8] |= 1 << uint(bit%8)
		}
	}

	body := make([]byte, 0, separateTotal+256)
	body = append(body, chunkBitmap...)

	bundleOffsets := make([]uint32, len(bundles))
	nextBundleOffset := uint32(BlockHeaderSize + bitmapBytes)
	for index, encoded := range separate {
		if _, bundled := bundleMembers[index]; bundled {
			nextBundleOffset += uint32(ChunkHeaderSize + eegcodec.BundleChannelDescSize)
		} else {
			nextBundleOffset += uint32(encoded.totalBytes)
		}
	}
	for index, bundle := range bundles {
		bundleOffsets[index] = nextBundleOffset
		nextBundleOffset += uint32(len(bundle.payload))
	}

	for i, ec := range separate {
		if !useBundle {
			body = append(body, ec.header...)
			body = append(body, ec.data...)
			continue
		}
		if ref, ok := bundleMembers[i]; ok {
			bundle := bundles[ref.bundleIndex]
			hdr, desc, err := w.encodeBundleRefChunk(ec.chunk, windowStartOffsetUS, ref.memberIndex, bundleOffsets[ref.bundleIndex], bundle.algo)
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
	for _, bundle := range bundles {
		body = append(body, bundle.payload...)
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

func extractBlockBundleAt(blockData []byte, hdr BlockHeader, bundleOffset uint32) ([]byte, error) {
	if !blockHasBundle(hdr) {
		return nil, nil
	}
	footerStart := len(blockData) - 8
	if footerStart < BlockHeaderSize {
		return nil, fmt.Errorf("bundle: block too short")
	}
	// Walk references to locate the next bundle. Bundle payloads are appended in
	// ascending offset order, so [bundleOffset,nextOffset) is self-contained.
	offset := BlockHeaderSize + int(hdr.ChunkBitmapBytes)
	nextBundleOffset := uint32(footerStart)
	for i := uint32(0); i < hdr.NumChunks; i++ {
		if offset+ChunkHeaderSize > footerStart {
			return nil, fmt.Errorf("bundle: chunk header truncated")
		}
		var ch ChunkHeader
		if err := ch.Deserialize(blockData[offset : offset+ChunkHeaderSize]); err != nil {
			return nil, err
		}
		dataStart := offset + ChunkHeaderSize
		dataEnd := dataStart + int(ch.CompressedSize)
		if dataEnd > footerStart {
			return nil, fmt.Errorf("bundle: chunk data truncated")
		}
		if ch.CompressAlgo == domain.CompressMultiChannelFLAC || ch.CompressAlgo == domain.CompressMultiChannelRice || ch.CompressAlgo == domain.CompressGraphRice {
			desc, err := eegcodec.ParseBundleChannelDesc(blockData[dataStart:dataEnd])
			if err != nil {
				return nil, err
			}
			if desc.BundleDataOffset > bundleOffset && desc.BundleDataOffset < nextBundleOffset {
				nextBundleOffset = desc.BundleDataOffset
			}
		}
		offset = dataEnd
	}
	if bundleOffset < uint32(offset) || bundleOffset >= uint32(footerStart) || nextBundleOffset > uint32(footerStart) || nextBundleOffset <= bundleOffset {
		return nil, fmt.Errorf("bundle: invalid payload span [%d:%d)", bundleOffset, nextBundleOffset)
	}
	return blockData[bundleOffset:nextBundleOffset], nil
}
