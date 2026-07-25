package tcpapi

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

type goldenFixture struct {
	Name            string `json:"name"`
	ProtocolVersion uint8  `json:"protocol_version"`
	MessageType     uint8  `json:"message_type"`
	PayloadHex      string `json:"payload_hex"`
	FrameHex        string `json:"frame_hex"`
}

func loadGoldenFixtures(t *testing.T) []goldenFixture {
	t.Helper()
	path := filepath.Join("..", "..", "..", "testdata", "tcp_protocol", "v2_frames.json")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var fixtures []goldenFixture
	require.NoError(t, json.Unmarshal(data, &fixtures))
	require.NotEmpty(t, fixtures)
	return fixtures
}

func TestGoldenFramesRemainByteCompatible(t *testing.T) {
	seen := make(map[string]bool)
	for _, fixture := range loadGoldenFixtures(t) {
		fixture := fixture
		t.Run(fixture.Name, func(t *testing.T) {
			require.False(t, seen[fixture.Name], "duplicate fixture name")
			seen[fixture.Name] = true
			require.Equal(t, ProtocolVersion, fixture.ProtocolVersion)

			wantPayload, err := hex.DecodeString(fixture.PayloadHex)
			require.NoError(t, err)
			wantFrame, err := hex.DecodeString(fixture.FrameHex)
			require.NoError(t, err)

			frame, err := ReadFrame(bytes.NewReader(wantFrame))
			require.NoError(t, err)
			require.Equal(t, fixture.MessageType, frame.MsgType)
			require.True(t, bytes.Equal(wantPayload, frame.Payload))

			var encoded bytes.Buffer
			require.NoError(t, WriteFrame(&encoded, frame.MsgType, frame.Payload))
			require.Equal(t, wantFrame, encoded.Bytes())

			validateGoldenPayload(t, fixture.Name, frame.Payload)
		})
	}
}

func validateGoldenPayload(t *testing.T, name string, payload []byte) {
	t.Helper()
	switch name {
	case "handshake_request":
		version, client, err := DecodeHandshakeReq(payload)
		require.NoError(t, err)
		require.Equal(t, ProtocolVersion, version)
		require.Equal(t, "golden-client", client)
	case "handshake_response":
		status, version, nonce, err := DecodeHandshakeResp(payload)
		require.NoError(t, err)
		require.Equal(t, uint8(HandshakeOK), status)
		require.Equal(t, "eegdb-1.0", version)
		require.Equal(t, []byte{1, 2, 3, 4}, nonce)
	case "auth_proof":
		token, proof, err := DecodeAuthProof(payload)
		require.NoError(t, err)
		require.Equal(t, "golden-token", token)
		require.Len(t, proof, 32)
	case "write_sample":
		studyID, channelID, sampleIndex, value, err := DecodeWriteSample(payload)
		require.NoError(t, err)
		require.Equal(t, "study-golden", studyID)
		require.Equal(t, uint16(7), channelID)
		require.Equal(t, uint64(100), sampleIndex)
		require.Equal(t, int32(-12), value)
	case "write_batch_int16":
		studyID, channelID, dataType, startIndex, count, data, err := DecodeWriteBatch(payload)
		require.NoError(t, err)
		require.Equal(t, "study-golden", studyID)
		require.Equal(t, uint16(7), channelID)
		require.Equal(t, uint8(1), dataType)
		require.Equal(t, uint64(100), startIndex)
		require.Equal(t, 3, count)
		require.NotEmpty(t, data)
	case "create_study":
		name, channels, attrs, source, err := DecodeCreateStudyWithSource(payload)
		require.NoError(t, err)
		require.Equal(t, "golden", name)
		require.JSONEq(t, `[{"channel_id":7}]`, string(channels))
		require.JSONEq(t, `{"subject":"S1"}`, string(attrs))
		require.JSONEq(t, `{"format":"EDF"}`, string(source))
	case "write_events_json":
		studyID, events, err := DecodeWriteEventsJSON(payload)
		require.NoError(t, err)
		require.Equal(t, "study-golden", studyID)
		require.JSONEq(t, `[{"type":"stimulus"}]`, string(events))
	case "flush_study", "get_study_request":
		studyID, err := DecodeStudyIDReq(payload)
		require.NoError(t, err)
		require.Equal(t, "study-golden", studyID)
	case "search_studies_request":
		attrs, err := DecodeSearchStudiesReq(payload)
		require.NoError(t, err)
		require.JSONEq(t, `{"subject":"S1"}`, string(attrs))
	case "read_batch_request":
		studyID, channelID, dataType, startIndex, count, err := DecodeReadBatchReq(payload)
		require.NoError(t, err)
		require.Equal(t, "study-golden", studyID)
		require.Equal(t, uint16(7), channelID)
		require.Equal(t, uint8(1), dataType)
		require.Equal(t, uint64(100), startIndex)
		require.Equal(t, uint32(3), count)
	case "read_events_json_request":
		studyID, filter, err := DecodeReadEventsJSONReq(payload)
		require.NoError(t, err)
		require.Equal(t, "study-golden", studyID)
		require.JSONEq(t, `{"source":"edf"}`, string(filter))
	case "error_response":
		code, message, err := DecodeError(payload)
		require.NoError(t, err)
		require.Equal(t, uint8(3), code)
		require.Equal(t, "golden error", message)
	}
}
