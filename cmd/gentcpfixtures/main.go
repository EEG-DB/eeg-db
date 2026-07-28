package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	protocolv1 "github.com/eegdb/eegdb/internal/gen/eegdb/v1"
	"github.com/eegdb/eegdb/internal/transport/tcpapi"
	"google.golang.org/protobuf/proto"
)

type fixture struct {
	Name        string `json:"name"`
	EnvelopeHex string `json:"envelope_hex"`
	FrameHex    string `json:"frame_hex"`
}

type fixtureFile struct {
	ProtocolVersion uint32    `json:"protocol_version"`
	FrameFormat     string    `json:"frame_format"`
	Fixtures        []fixture `json:"fixtures"`
}

func main() {
	envelopes := []struct {
		name     string
		envelope *protocolv1.Envelope
	}{
		{"handshake_request", envelope(1, &protocolv1.Envelope{Body: &protocolv1.Envelope_HandshakeRequest{
			HandshakeRequest: &protocolv1.HandshakeRequest{ClientName: "golden-client"},
		}})},
		{"handshake_response", envelope(1, &protocolv1.Envelope{Body: &protocolv1.Envelope_HandshakeResponse{
			HandshakeResponse: &protocolv1.HandshakeResponse{ServerVersion: "1.0.0", AuthRequired: true, Nonce: []byte{1, 2, 3, 4}},
		}})},
		{"write_batch_float32", envelope(2, &protocolv1.Envelope{Body: &protocolv1.Envelope_WriteBatchRequest{
			WriteBatchRequest: &protocolv1.WriteBatchRequest{
				StudyId: "study-golden", ChannelId: 7, DataType: protocolv1.DataType_DATA_TYPE_FLOAT32,
				StartIndex: 100, SampleCount: 2, SamplesLe: []byte{0, 0, 192, 63, 0, 0, 16, 192},
			},
		}})},
		{"write_events", envelope(3, &protocolv1.Envelope{Body: &protocolv1.Envelope_WriteEventsRequest{
			WriteEventsRequest: &protocolv1.WriteEventsRequest{
				StudyId: "study-golden",
				Events: []*protocolv1.Event{{
					EventId: "event-1", Type: "stimulus", OnsetUs: 123456, DurationUs: 1000,
					ChannelId: 65535, Code: "S1", Source: "golden", Attributes: map[string]string{"run": "1"},
				}},
			},
		}})},
		{"query_channel", envelope(4, &protocolv1.Envelope{Body: &protocolv1.Envelope_QueryChannelRequest{
			QueryChannelRequest: &protocolv1.QueryChannelRequest{
				StudyId: "study-golden", ChannelId: 7, StartIndex: ptr(uint64(10)), EndIndex: ptr(uint64(20)),
				Physical: true, ReferenceChannelIds: []uint32{8, 9},
			},
		}})},
		{"error_response", envelope(4, &protocolv1.Envelope{Body: &protocolv1.Envelope_ErrorResponse{
			ErrorResponse: &protocolv1.ErrorResponse{
				Code: protocolv1.ErrorCode_ERROR_CODE_INVALID_REQUEST, Message: "golden error",
			},
		}})},
	}

	output := fixtureFile{
		ProtocolVersion: tcpapi.ProtobufProtocolVersion,
		FrameFormat:     `EDB | uint32-le length | protobuf Envelope | uint32-le CRC32C`,
		Fixtures:        make([]fixture, 0, len(envelopes)),
	}
	for _, item := range envelopes {
		envelopeBytes, err := (proto.MarshalOptions{Deterministic: true}).Marshal(item.envelope)
		must(err)
		var frame bytes.Buffer
		must(tcpapi.WriteProtobufEnvelope(&frame, item.envelope))
		output.Fixtures = append(output.Fixtures, fixture{
			Name: item.name, EnvelopeHex: hex.EncodeToString(envelopeBytes), FrameHex: hex.EncodeToString(frame.Bytes()),
		})
	}

	data, err := json.MarshalIndent(output, "", "  ")
	must(err)
	data = append(data, '\n')
	path := filepath.Join("testdata", "tcp_protobuf_v1", "frames.json")
	must(os.MkdirAll(filepath.Dir(path), 0o755))
	must(os.WriteFile(path, data, 0o644))
	fmt.Println(path)
}

func envelope(requestID uint64, value *protocolv1.Envelope) *protocolv1.Envelope {
	value.ProtocolVersion = tcpapi.ProtobufProtocolVersion
	value.RequestId = requestID
	value.DatabaseId = "default"
	return value
}

func ptr[T any](value T) *T {
	return &value
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
