package tcpapi

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFrameEnvelopeIgnoresUnknownFields(t *testing.T) {
	envelope := encodeFrameEnvelope(MsgHeartbeatReq, nil)
	envelope = appendProtoVarintField(envelope, 99, 42)
	envelope = appendProtoBytesField(envelope, 100, []byte("future"))

	var framed bytes.Buffer
	require.NoError(t, binary.Write(&framed, binary.LittleEndian, uint32(len(envelope))))
	_, err := framed.Write(envelope)
	require.NoError(t, err)

	frame, err := ReadFrame(&framed)
	require.NoError(t, err)
	require.Equal(t, uint8(MsgHeartbeatReq), frame.MsgType)
	require.Empty(t, frame.Payload)
}

func TestReadFrameRejectsTruncatedInput(t *testing.T) {
	tests := map[string][]byte{
		"empty":          nil,
		"partial_length": {0, 0, 0},
		"missing_body":   {0, 0, 0, 5},
		"partial_body":   {0, 0, 0, 5, 0x08, 0x02},
	}
	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := ReadFrame(bytes.NewReader(data))
			require.Error(t, err)
		})
	}
}

func TestFrameEnvelopeRejectsInvalidWireTypes(t *testing.T) {
	envelope := encodeFrameEnvelope(MsgHeartbeatReq, nil)
	envelope = append(envelope, 0x0f) // field 1 with unsupported wire type 7
	_, err := decodeFrameEnvelope(envelope)
	require.Error(t, err)
}

func FuzzDecodeFrameEnvelope(f *testing.F) {
	f.Add(encodeFrameEnvelope(MsgHeartbeatReq, nil))
	f.Add(encodeFrameEnvelope(MsgWriteSample, EncodeWriteSample("study", 1, 2, -3)))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = decodeFrameEnvelope(data)
	})
}

func FuzzDecodeWriteBatch(f *testing.F) {
	seed, err := EncodeWriteBatch("study", 1, 1, 0, []int16{-1, 0, 1})
	require.NoError(f, err)
	f.Add(seed)
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _, _, _, _, _, _ = DecodeWriteBatch(data)
	})
}
