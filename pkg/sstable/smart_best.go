package sstable

import (
	"math"
	"math/bits"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/domain"
)

const smartExploreInterval = 64

// signalProfile intentionally contains only O(n) integer-domain features. It
// is cheap enough for the import path and captures the dimensions that matter
// most to predictive lossless codecs: effective range, first/second residual
// size, repeated samples, and cross-channel residual similarity.
type signalProfile struct {
	rangeBits           uint8
	deltaBits           uint8
	zeroPermille        uint16
	secondRatioPermille uint16
	crossPermille       uint16
}

type smartChunkChoice struct {
	algo    uint8
	profile signalProfile
	uses    uint32
}

type bundleChoiceKey struct {
	dataType    uint8
	count       int
	samples     int
	rateBits    uint64
	channelHash uint64
}

type smartBundleChoice struct {
	algo    uint8 // zero means separate chunks won the exploration
	profile signalProfile
	uses    uint32
}

func (w *Writer) preferredChunkAlgorithm(chunk domain.ColumnChunk) (uint8, bool) {
	if w.blockCodec != eegcodec.BlockCodecBest || w.lossyCodec != eegcodec.LossyCodecNone ||
		(chunk.DataType != domain.DataTypeADC_RAW_INT16 && chunk.DataType != domain.DataTypeADC_RAW_INT24) {
		return 0, false
	}
	profile := profileChunk(chunk)
	choice, ok := w.smartChunks[chunk.ChannelID]
	if !ok || choice.uses%smartExploreInterval == 0 || profileDrifted(choice.profile, profile) {
		return 0, false
	}
	return choice.algo, true
}

func (w *Writer) observeChunkAlgorithm(chunk domain.ColumnChunk, algo uint8, reused bool) {
	if w.blockCodec != eegcodec.BlockCodecBest || w.lossyCodec != eegcodec.LossyCodecNone ||
		(chunk.DataType != domain.DataTypeADC_RAW_INT16 && chunk.DataType != domain.DataTypeADC_RAW_INT24) {
		return
	}
	profile := profileChunk(chunk)
	choice := w.smartChunks[chunk.ChannelID]
	choice.uses++
	if !reused || choice.algo == 0 {
		choice.algo = algo
		choice.profile = profile
	} else {
		choice.profile = blendProfile(choice.profile, profile)
	}
	w.smartChunks[chunk.ChannelID] = choice
}

func profileChunk(chunk domain.ColumnChunk) signalProfile {
	switch chunk.DataType {
	case domain.DataTypeADC_RAW_INT16:
		return profileInt16(chunk.Samples)
	case domain.DataTypeADC_RAW_INT24:
		return profileInt32(chunk.Samples24)
	default:
		return signalProfile{}
	}
}

func profileInt16(samples []int16) signalProfile {
	return profileValues(samples)
}

func profileInt32(samples []int32) signalProfile { return profileValues(samples) }

func profileValues[T ~int16 | ~int32](samples []T) signalProfile {
	if len(samples) < 2 {
		return signalProfile{}
	}
	step := (len(samples) - 1) / 1024
	if step < 1 {
		step = 1
	}
	minValue, maxValue := int64(samples[0]), int64(samples[0])
	var maxDelta uint64
	var zero, count uint64
	var firstAbs, secondAbs uint64
	previous := int64(samples[0])
	var previousDelta int64
	for i := step; i < len(samples); i += step {
		value := int64(samples[i])
		if value < minValue {
			minValue = value
		}
		if value > maxValue {
			maxValue = value
		}
		delta := value - previous
		absolute := abs64(delta)
		if absolute == 0 {
			zero++
		}
		if absolute > maxDelta {
			maxDelta = absolute
		}
		firstAbs += absolute
		if count > 0 {
			secondAbs += abs64(delta - previousDelta)
		}
		previous, previousDelta = value, delta
		count++
	}
	valueRange := uint64(maxValue - minValue)
	return signalProfile{
		rangeBits:           uint8(bits.Len64(valueRange)),
		deltaBits:           uint8(bits.Len64(maxDelta)),
		zeroPermille:        uint16(1000 * zero / max64(count, 1)),
		secondRatioPermille: uint16(min64(65535, 1000*secondAbs/max64(firstAbs, 1))),
	}
}

func profileDrifted(old, current signalProfile) bool {
	return absInt(int(old.rangeBits)-int(current.rangeBits)) > 2 ||
		absInt(int(old.deltaBits)-int(current.deltaBits)) > 2 ||
		absInt(int(old.zeroPermille)-int(current.zeroPermille)) > 180 ||
		absInt(int(old.secondRatioPermille)-int(current.secondRatioPermille)) > 300 ||
		absInt(int(old.crossPermille)-int(current.crossPermille)) > 180
}

func blendProfile(a, b signalProfile) signalProfile {
	return signalProfile{
		rangeBits:           uint8((uint16(a.rangeBits)*3 + uint16(b.rangeBits)) / 4),
		deltaBits:           uint8((uint16(a.deltaBits)*3 + uint16(b.deltaBits)) / 4),
		zeroPermille:        uint16((uint32(a.zeroPermille)*3 + uint32(b.zeroPermille)) / 4),
		secondRatioPermille: uint16((uint32(a.secondRatioPermille)*3 + uint32(b.secondRatioPermille)) / 4),
		crossPermille:       uint16((uint32(a.crossPermille)*3 + uint32(b.crossPermille)) / 4),
	}
}

func abs64(value int64) uint64 {
	if value < 0 {
		return uint64(-value)
	}
	return uint64(value)
}
func min64(a, b uint64) uint64 {
	if a < b {
		return a
	}
	return b
}
func max64(a, b uint64) uint64 {
	if a > b {
		return a
	}
	return b
}
func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

func makeBundleChoiceKey(group []int, chunks []domain.ColumnChunk, channels []domain.ChannelDef) bundleChoiceKey {
	first := chunks[group[0]]
	hash := uint64(1469598103934665603)
	for _, index := range group {
		hash ^= uint64(chunks[index].ChannelID)
		hash *= 1099511628211
	}
	return bundleChoiceKey{first.DataType, len(group), domain.ColumnChunkCount(first), math.Float64bits(sampleRateForChannelDef(channels, first.ChannelID)), hash}
}

func profileBundle(group []int, chunks []domain.ColumnChunk) signalProfile {
	profile := profileChunk(chunks[group[0]])
	limit := len(group)
	if limit > 8 {
		limit = 8
	}
	var residual, baseline uint64
	var count uint64
	for g := 1; g < limit; g++ {
		left, right := chunks[group[g-1]], chunks[group[g]]
		leftLen, rightLen := domain.ColumnChunkCount(left), domain.ColumnChunkCount(right)
		if leftLen != rightLen || leftLen < 2 {
			continue
		}
		step := (leftLen - 1) / 256
		if step < 1 {
			step = 1
		}
		for i := step; i < leftLen; i += step {
			dx := chunkValueAt(left, i) - chunkValueAt(left, i-step)
			dy := chunkValueAt(right, i) - chunkValueAt(right, i-step)
			residual += abs64(dx - dy)
			baseline += abs64(dx) + abs64(dy)
			count++
		}
	}
	if count > 0 {
		profile.crossPermille = uint16(min64(65535, 1000*residual/max64(baseline, 1)))
	}
	return profile
}

func chunkValueAt(chunk domain.ColumnChunk, index int) int64 {
	if chunk.DataType == domain.DataTypeADC_RAW_INT24 {
		return int64(chunk.Samples24[index])
	}
	return int64(chunk.Samples[index])
}
