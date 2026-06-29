package tcp

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFrameRoundTrip(t *testing.T) {
	var buf bytes.Buffer

	payload := []byte{0x01, 0x02, 0x03, 0x04}
	err := WriteFrame(&buf, MsgWriteSample, payload)
	require.NoError(t, err)

	frame, err := ReadFrame(&buf)
	require.NoError(t, err)
	assert.Equal(t, MsgWriteSample, frame.MsgType)
	assert.Equal(t, payload, frame.Payload)
}

func TestFrameEmptyPayload(t *testing.T) {
	var buf bytes.Buffer

	err := WriteFrame(&buf, MsgHeartbeatReq, nil)
	require.NoError(t, err)

	frame, err := ReadFrame(&buf)
	require.NoError(t, err)
	assert.Equal(t, MsgHeartbeatReq, frame.MsgType)
	assert.Len(t, frame.Payload, 0)
}

func TestFrameCRCMismatch(t *testing.T) {
	// Write a valid frame
	var buf bytes.Buffer
	err := WriteFrame(&buf, MsgWriteSample, []byte{1, 2, 3})
	require.NoError(t, err)

	// Corrupt the data
	data := buf.Bytes()
	data[len(data)-1] ^= 0xFF // Flip last byte of CRC

	// Try to read corrupted frame
	_, err = ReadFrame(bytes.NewReader(data))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "crc mismatch")
}

func TestReadFrameRejectsOversizedFrame(t *testing.T) {
	var buf bytes.Buffer
	buf.Write([]byte{MagicByte1, MagicByte2})
	var lenBuf [4]byte
	binary.LittleEndian.PutUint32(lenBuf[:], MaxFrameSize+1)
	buf.Write(lenBuf[:])

	_, err := ReadFrame(&buf)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "frame too large")
}

func TestFrameInvalidMagic(t *testing.T) {
	data := []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00} // Invalid magic
	_, err := ReadFrame(bytes.NewReader(data))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid magic")
}

func TestHandshakeRoundTrip(t *testing.T) {
	encoded := EncodeHandshakeReq("test-client")
	version, name, err := DecodeHandshakeReq(encoded)
	require.NoError(t, err)
	assert.Equal(t, ProtocolVersion, version)
	assert.Equal(t, "test-client", name)
}

func TestHandshakeRespRoundTrip(t *testing.T) {
	nonce := make([]byte, 32)
	for i := range nonce {
		nonce[i] = byte(i)
	}
	encoded := EncodeHandshakeResp(HandshakeOK, "eegdb-1.0", nonce)
	status, version, gotNonce, err := DecodeHandshakeResp(encoded)
	require.NoError(t, err)
	assert.Equal(t, HandshakeOK, status)
	assert.Equal(t, "eegdb-1.0", version)
	assert.Equal(t, nonce, gotNonce)

	encoded2 := EncodeHandshakeResp(HandshakeOK, "eegdb-1.0", nil)
	status2, version2, nonce2, err := DecodeHandshakeResp(encoded2)
	require.NoError(t, err)
	assert.Equal(t, HandshakeOK, status2)
	assert.Equal(t, "eegdb-1.0", version2)
	assert.Empty(t, nonce2)
}

func TestAuthProofRoundTrip(t *testing.T) {
	proof := make([]byte, 32)
	for i := range proof {
		proof[i] = byte(i + 1)
	}
	encoded, err := EncodeAuthProof("mytoken", proof)
	require.NoError(t, err)
	name, gotProof, err := DecodeAuthProof(encoded)
	require.NoError(t, err)
	assert.Equal(t, "mytoken", name)
	assert.Equal(t, proof, gotProof)
}

func TestWriteSampleRoundTrip(t *testing.T) {
	encoded := EncodeWriteSample("study_001", 5, 1000, 1234)
	studyID, chID, idx, val, err := DecodeWriteSample(encoded)
	require.NoError(t, err)
	assert.Equal(t, "study_001", studyID)
	assert.Equal(t, uint16(5), chID)
	assert.Equal(t, uint64(1000), idx)
	assert.Equal(t, int32(1234), val)
}

func TestWriteBatchInt16RoundTrip(t *testing.T) {
	data := []int16{10, 20, 30, 40, 50}
	encoded, err := EncodeWriteBatch("study_001", 3, 0x01, 1000, data)
	require.NoError(t, err)

	studyID, chID, dataType, startIdx, count, sampleData, err := DecodeWriteBatch(encoded)
	require.NoError(t, err)
	assert.Equal(t, "study_001", studyID)
	assert.Equal(t, uint16(3), chID)
	assert.Equal(t, uint8(0x01), dataType)
	assert.Equal(t, uint64(1000), startIdx)
	assert.Equal(t, 5, count)
	assert.Len(t, sampleData, 10) // 5 samples * 2 bytes
}

func TestWriteBatchFloat32RoundTrip(t *testing.T) {
	data := []float32{1.5, 2.5, 3.5}
	encoded, err := EncodeWriteBatch("study_002", 0, 0x03, 1000, data)
	require.NoError(t, err)

	_, _, dataType, _, count, sampleData, err := DecodeWriteBatch(encoded)
	require.NoError(t, err)
	assert.Equal(t, uint8(0x03), dataType)
	assert.Equal(t, 3, count)
	assert.Len(t, sampleData, 12) // 3 samples * 4 bytes
}

func TestWriteBatchFloat64RoundTrip(t *testing.T) {
	data := []float64{1.1, 2.2, 3.3, 4.4}
	encoded, err := EncodeWriteBatch("study_003", 1, 0x04, 2000, data)
	require.NoError(t, err)

	_, _, dataType, _, count, sampleData, err := DecodeWriteBatch(encoded)
	require.NoError(t, err)
	assert.Equal(t, uint8(0x04), dataType)
	assert.Equal(t, 4, count)
	assert.Len(t, sampleData, 32) // 4 samples * 8 bytes
}

func TestWriteBatchUnsupportedType(t *testing.T) {
	_, err := EncodeWriteBatch("study", 0, 0x01, 0, "not an array")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported data type")
}

func TestErrorRoundTrip(t *testing.T) {
	encoded := EncodeError(0x42, "something went wrong")
	code, msg, err := DecodeError(encoded)
	require.NoError(t, err)
	assert.Equal(t, uint8(0x42), code)
	assert.Equal(t, "something went wrong", msg)
}

func BenchmarkWriteFrame(b *testing.B) {
	payload := make([]byte, 100)
	var buf bytes.Buffer
	for i := 0; i < b.N; i++ {
		buf.Reset()
		WriteFrame(&buf, MsgWriteBatch, payload)
	}
}

func BenchmarkReadFrame(b *testing.B) {
	payload := make([]byte, 100)
	var buf bytes.Buffer
	WriteFrame(&buf, MsgWriteBatch, payload)
	data := buf.Bytes()

	for i := 0; i < b.N; i++ {
		ReadFrame(bytes.NewReader(data))
	}
}

func BenchmarkEncodeWriteBatchInt16_1000(b *testing.B) {
	data := make([]int16, 1000)
	for i := 0; i < b.N; i++ {
		EncodeWriteBatch("study", 0, 0x01, 0, data)
	}
}
