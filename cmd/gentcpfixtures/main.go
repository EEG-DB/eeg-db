// Command gentcpfixtures generates deterministic TCP protocol golden frames.
package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/eegdb/eegdb/pkg/api/tcpapi"
)

type fixture struct {
	Name            string `json:"name"`
	ProtocolVersion uint8  `json:"protocol_version"`
	MessageType     uint8  `json:"message_type"`
	PayloadHex      string `json:"payload_hex"`
	FrameHex        string `json:"frame_hex"`
}

func main() {
	output := flag.String("output", "testdata/tcp_protocol/v2_frames.json", "fixture output path")
	flag.Parse()

	authProof, err := tcpapi.EncodeAuthProof("golden-token", bytes.Repeat([]byte{0x5a}, 32))
	must(err)
	writeBatch, err := tcpapi.EncodeWriteBatch("study-golden", 7, 1, 100, []int16{-2, 0, 2})
	must(err)
	readBatchResp, err := tcpapi.EncodeReadBatchResp("study-golden", 7, 1, 100, []int16{-2, 0, 2})
	must(err)

	cases := []struct {
		name    string
		msgType uint8
		payload []byte
	}{
		{"handshake_request", tcpapi.MsgHandshakeReq, tcpapi.EncodeHandshakeReq("golden-client")},
		{"handshake_response", tcpapi.MsgHandshakeResp, tcpapi.EncodeHandshakeResp(tcpapi.HandshakeOK, "eegdb-1.0", []byte{1, 2, 3, 4})},
		{"auth_proof", tcpapi.MsgAuthProof, authProof},
		{"auth_response", tcpapi.MsgAuthResp, tcpapi.EncodeAuthResp(0)},
		{"write_sample", tcpapi.MsgWriteSample, tcpapi.EncodeWriteSample("study-golden", 7, 100, -12)},
		{"write_batch_int16", tcpapi.MsgWriteBatch, writeBatch},
		{"create_study", tcpapi.MsgCreateStudy, tcpapi.EncodeCreateStudyWithSource("golden", []byte(`[{"channel_id":7}]`), []byte(`{"subject":"S1"}`), []byte(`{"format":"EDF"}`))},
		{"write_events_json", tcpapi.MsgWriteEventsJSON, tcpapi.EncodeWriteEventsJSON("study-golden", []byte(`[{"type":"stimulus"}]`))},
		{"flush_study", tcpapi.MsgFlushStudy, tcpapi.EncodeFlushStudy("study-golden")},
		{"heartbeat_request", tcpapi.MsgHeartbeatReq, nil},
		{"get_study_request", tcpapi.MsgGetStudyReq, tcpapi.EncodeStudyIDReq("study-golden")},
		{"search_studies_request", tcpapi.MsgSearchStudiesReq, tcpapi.EncodeSearchStudiesReq([]byte(`{"subject":"S1"}`))},
		{"read_batch_request", tcpapi.MsgReadBatchReq, tcpapi.EncodeReadBatchReq("study-golden", 7, 1, 100, 3)},
		{"read_batch_response", tcpapi.MsgReadBatchResp, readBatchResp},
		{"read_compressed_request", tcpapi.MsgReadCompressedBatchReq, tcpapi.EncodeReadCompressedBatchReq("study-golden", 7, 1, 100, 3, 1)},
		{"read_events_request", tcpapi.MsgReadEventsReq, tcpapi.EncodeReadEventsReq("study-golden", []byte(`{"type":"stimulus"}`))},
		{"read_events_json_request", tcpapi.MsgReadEventsJSONReq, tcpapi.EncodeReadEventsJSONReq("study-golden", []byte(`{"source":"edf"}`))},
		{"error_response", tcpapi.MsgError, tcpapi.EncodeError(3, "golden error")},
		{"close", tcpapi.MsgClose, nil},
	}

	fixtures := make([]fixture, 0, len(cases))
	for _, tc := range cases {
		var frame bytes.Buffer
		must(tcpapi.WriteFrame(&frame, tc.msgType, tc.payload))
		fixtures = append(fixtures, fixture{
			Name:            tc.name,
			ProtocolVersion: tcpapi.ProtocolVersion,
			MessageType:     tc.msgType,
			PayloadHex:      hex.EncodeToString(tc.payload),
			FrameHex:        hex.EncodeToString(frame.Bytes()),
		})
	}

	data, err := json.MarshalIndent(fixtures, "", "  ")
	must(err)
	data = append(data, '\n')
	must(os.MkdirAll(filepath.Dir(*output), 0o755))
	must(os.WriteFile(*output, data, 0o644))
	fmt.Printf("wrote %d fixtures to %s\n", len(fixtures), *output)
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
