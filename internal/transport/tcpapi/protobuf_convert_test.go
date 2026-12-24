package tcpapi

import (
	"math"
	"testing"
	"time"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	protocolv1 "github.com/EEG-DB/eeg-db/proto/gen/go/eegdb/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProtobufDomainConversions(t *testing.T) {
	study := &domain.Study{
		StudyID:   "study-1",
		Name:      "test",
		CreatedAt: time.Unix(123, 0).UTC(),
		Attributes: domain.StudyAttrs{
			Lab:                   "lab",
			PrincipalInvestigator: "pi",
			Custom:                map[string]string{"subject": "s1"},
		},
		Channels: []domain.ChannelDef{{
			ChannelID:  7,
			Label:      "F3",
			DataType:   domain.DataTypeFLOAT32,
			SampleRate: 512,
		}},
		SourceFile: &domain.SourceFileMetadata{OriginalName: "sample.fif", ImportedAt: time.Unix(456, 0).UTC()},
		NumSamples: 10,
	}

	wire := studyToProto(study.Metadata())
	assert.Equal(t, study.StudyID, wire.GetStudyId())
	assert.Equal(t, "pi", wire.GetAttributes().GetPrincipalInvestigator())
	assert.Equal(t, protocolv1.DataType_DATA_TYPE_FLOAT32, wire.GetChannels()[0].GetDataType())
	assert.Equal(t, study.SourceFile.ImportedAt.UnixMilli(), wire.GetSourceFile().GetImportedAtUnixMs())

	channel, err := channelFromProto(wire.GetChannels()[0])
	require.NoError(t, err)
	assert.Equal(t, study.Channels[0].ChannelID, channel.ChannelID)
	assert.Equal(t, study.Channels[0].DataType, channel.DataType)

	event := domain.Event{EventID: "event-1", Type: "marker", Onset: 100, ChannelID: 0xffff, Code: "start", Attributes: map[string]string{"run": "1"}}
	roundTrip, err := eventFromProto(eventToProto(event))
	require.NoError(t, err)
	assert.Equal(t, event, roundTrip)
}

func TestProtobufSampleBytesRoundTrip(t *testing.T) {
	tests := []any{
		[]int16{-2, 0, 3},
		[]int32{-8388608, 0, 8388607},
		[]float32{-1.5, 0, 2.25},
		[]float64{-1.5, 0, 2.25},
		[]int64{-9, 0, 11},
	}
	for _, values := range tests {
		raw, count, dataType, err := encodeSampleBytes(values)
		require.NoError(t, err)
		got, err := decodeSampleBytes(dataType, count, raw)
		require.NoError(t, err)
		assert.Equal(t, values, got)
	}
}

func TestDecodeSampleBytesRejectsSizeMismatch(t *testing.T) {
	_, err := decodeSampleBytes(protocolv1.DataType_DATA_TYPE_FLOAT64, 2, make([]byte, 8))
	require.Error(t, err)
}

func TestChannelFromProtoRejectsNarrowingOverflow(t *testing.T) {
	_, err := channelFromProto(&protocolv1.ChannelDefinition{
		ChannelId:  1,
		DataType:   protocolv1.DataType_DATA_TYPE_INT16,
		DigitalMin: int64(math.MinInt32) - 1,
	})
	require.ErrorContains(t, err, "digital_min out of range")
}

func TestProtobufBlockCodecMapping(t *testing.T) {
	tests := []struct {
		wire protocolv1.BlockCodec
		want eegcodec.BlockCodec
	}{
		{protocolv1.BlockCodec_BLOCK_CODEC_LZ4, eegcodec.BlockCodecLZ4},
		{protocolv1.BlockCodec_BLOCK_CODEC_ZSTD, eegcodec.BlockCodecZstd},
		{protocolv1.BlockCodec_BLOCK_CODEC_FLAC, eegcodec.BlockCodecFLAC},
		{protocolv1.BlockCodec_BLOCK_CODEC_WAVPACK, eegcodec.BlockCodecWavPack},
		{protocolv1.BlockCodec_BLOCK_CODEC_FAST, eegcodec.BlockCodecFast},
		{protocolv1.BlockCodec_BLOCK_CODEC_BALANCED, eegcodec.BlockCodecBalanced},
		{protocolv1.BlockCodec_BLOCK_CODEC_SMALLEST, eegcodec.BlockCodecSmallest},
		{protocolv1.BlockCodec_BLOCK_CODEC_UNSPECIFIED, eegcodec.BlockCodecBalanced},
	}
	for _, test := range tests {
		got, err := blockCodecFromProto(test.wire)
		require.NoError(t, err)
		assert.Equal(t, test.want, got)
	}
}
