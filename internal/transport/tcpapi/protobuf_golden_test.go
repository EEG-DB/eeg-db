package tcpapi

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	protocolv1 "github.com/EEG-DB/eeg-db/proto/gen/go/eegdb/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestProtobufV1GoldenFrames(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "tests/testdata", "tcp_protobuf_v1", "frames.json"))
	require.NoError(t, err)
	var golden struct {
		ProtocolVersion uint32 `json:"protocol_version"`
		Fixtures        []struct {
			Name        string `json:"name"`
			EnvelopeHex string `json:"envelope_hex"`
			FrameHex    string `json:"frame_hex"`
		} `json:"fixtures"`
	}
	require.NoError(t, json.Unmarshal(data, &golden))
	assert.Equal(t, ProtobufProtocolVersion, golden.ProtocolVersion)
	require.NotEmpty(t, golden.Fixtures)

	for _, item := range golden.Fixtures {
		t.Run(item.Name, func(t *testing.T) {
			envelopeBytes, err := hex.DecodeString(item.EnvelopeHex)
			require.NoError(t, err)
			frameBytes, err := hex.DecodeString(item.FrameHex)
			require.NoError(t, err)

			envelope := new(protocolv1.Envelope)
			require.NoError(t, proto.Unmarshal(envelopeBytes, envelope))
			var encoded bytes.Buffer
			require.NoError(t, WriteProtobufEnvelope(&encoded, envelope))
			assert.Equal(t, frameBytes, encoded.Bytes())

			decoded, err := NewProtobufFrameReader(bytes.NewReader(frameBytes)).ReadEnvelope()
			require.NoError(t, err)
			assert.True(t, proto.Equal(envelope, decoded))
		})
	}
}
