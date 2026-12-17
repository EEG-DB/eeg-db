package tcpapi

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"testing"

	protocolv1 "github.com/EEG-DB/eeg-db/internal/gen/eegdb/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProtobufFrameRoundTrip(t *testing.T) {
	envelope := handshakeEnvelope(42, "python-client")
	var wire bytes.Buffer
	require.NoError(t, WriteProtobufEnvelope(&wire, envelope))

	frame := wire.Bytes()
	require.Equal(t, []byte("EDB"), frame[:3])
	length := binary.LittleEndian.Uint32(frame[3:7])
	assert.Equal(t, len(frame), int(length)+11)
	assert.Equal(t, crc32.Checksum(frame[:len(frame)-4], crc32cTable), binary.LittleEndian.Uint32(frame[len(frame)-4:]))

	got, err := NewProtobufFrameReader(bytes.NewReader(frame)).ReadEnvelope()
	require.NoError(t, err)
	assert.Equal(t, uint64(42), got.GetRequestId())
	assert.Equal(t, "python-client", got.GetHandshakeRequest().GetClientName())
}

func TestProtobufFrameReaderResynchronizesAfterGarbage(t *testing.T) {
	var valid bytes.Buffer
	require.NoError(t, WriteProtobufEnvelope(&valid, handshakeEnvelope(1, "client")))
	reader := NewProtobufFrameReader(bytes.NewReader(append([]byte("garbage"), valid.Bytes()...)))

	_, err := reader.ReadEnvelope()
	require.Error(t, err)
	assert.True(t, IsRecoverableFrameError(err))

	got, err := reader.ReadEnvelope()
	require.NoError(t, err)
	assert.Equal(t, uint64(1), got.GetRequestId())
}

func TestProtobufFrameReaderContinuesAfterBadCRC(t *testing.T) {
	var first bytes.Buffer
	require.NoError(t, WriteProtobufEnvelope(&first, handshakeEnvelope(1, "bad")))
	corrupt := append([]byte(nil), first.Bytes()...)
	corrupt[len(corrupt)-1] ^= 0xff

	var second bytes.Buffer
	require.NoError(t, WriteProtobufEnvelope(&second, handshakeEnvelope(2, "good")))
	reader := NewProtobufFrameReader(bytes.NewReader(append(corrupt, second.Bytes()...)))

	_, err := reader.ReadEnvelope()
	require.Error(t, err)
	assert.True(t, IsRecoverableFrameError(err))

	got, err := reader.ReadEnvelope()
	require.NoError(t, err)
	assert.Equal(t, uint64(2), got.GetRequestId())
}

func TestProtobufFrameReaderContinuesAfterInvalidLength(t *testing.T) {
	invalid := append([]byte("EDB"), []byte{0, 0, 0, 0}...)
	var valid bytes.Buffer
	require.NoError(t, WriteProtobufEnvelope(&valid, handshakeEnvelope(3, "valid")))
	reader := NewProtobufFrameReader(bytes.NewReader(append(invalid, valid.Bytes()...)))

	_, err := reader.ReadEnvelope()
	require.Error(t, err)
	assert.True(t, IsRecoverableFrameError(err))

	got, err := reader.ReadEnvelope()
	require.NoError(t, err)
	assert.Equal(t, uint64(3), got.GetRequestId())
}

func TestWriteProtobufEnvelopeRejectsMissingBody(t *testing.T) {
	err := WriteProtobufEnvelope(&bytes.Buffer{}, &protocolv1.Envelope{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "body")
}

func handshakeEnvelope(requestID uint64, clientName string) *protocolv1.Envelope {
	return &protocolv1.Envelope{
		ProtocolVersion: ProtobufProtocolVersion,
		RequestId:       requestID,
		DatabaseId:      "default",
		Body: &protocolv1.Envelope_HandshakeRequest{
			HandshakeRequest: &protocolv1.HandshakeRequest{ClientName: clientName},
		},
	}
}
