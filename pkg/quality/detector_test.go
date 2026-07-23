package quality

import (
	"testing"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDetectInt16ChannelFlatlineSaturationAndBadChannel(t *testing.T) {
	ch := common.ChannelDef{
		ChannelID:  3,
		DataType:   common.DataTypeADC_RAW_INT16,
		SampleRate: 256,
		DigitalMin: -32768,
		DigitalMax: 32767,
	}
	samples := make([]int16, 256)
	for i := range samples {
		samples[i] = 32767
	}
	opts := DefaultDetectorOptions()
	opts.WindowSamples = 128
	opts.FlatlineMinSamples = 64
	opts.SaturationRatio = 0.5
	opts.BadChannelRatio = 0.2

	annotations := DetectInt16Channel("s1", ch, 1000, samples, opts)
	require.NotEmpty(t, annotations)

	types := map[string]bool{}
	for _, annotation := range annotations {
		types[annotation.Type] = true
		require.NotNil(t, annotation.ChannelID)
		assert.Equal(t, uint16(3), *annotation.ChannelID)
		assert.Equal(t, "s1", annotation.StudyID)
		assert.Greater(t, annotation.EndIndex, annotation.StartIndex)
	}
	assert.True(t, types[common.QualityTypeFlatline])
	assert.True(t, types[common.QualityTypeSaturation])
	assert.True(t, types[common.QualityTypeBadChannel])
}

func TestDetectInt16ChannelSpike(t *testing.T) {
	ch := common.ChannelDef{ChannelID: 1, DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512}
	samples := []int16{0, 10, -20, 25000, -25000, 15, 20}
	opts := DefaultDetectorOptions()
	opts.WindowSamples = len(samples)
	opts.SpikeDeltaAbs = 30000
	opts.HighAmplitudeAbs = 32000
	opts.BadChannelRatio = 1

	annotations := DetectInt16Channel("s1", ch, 0, samples, opts)
	require.Len(t, annotations, 1)
	assert.Equal(t, common.QualityTypeSpike, annotations[0].Type)
}
