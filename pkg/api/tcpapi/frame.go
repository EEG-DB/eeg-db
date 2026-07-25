// Package tcpapi implements a length-prefixed TCP protocol whose transport-level
// envelope uses protobuf wire format.
//
// On the wire:
//
//	+--------+-----------------------------+
//	| Length | Protobuf Envelope           |
//	| 4B LE  | N bytes                     |
//	+--------+-----------------------------+
//
// The envelope stores protocol version, message kind, optional request id, and
// a payload bytes field. Existing message-specific payload encodings can remain
// unchanged while the outer transport has moved to protobuf.
//
// Message Types:
//
//	0x01 - HandshakeReq:  Client -> Server, establishes session
//	        Payload: [protocol_version:1][client_name_len:1][client_name:N]
//	0x02 - HandshakeResp: Server -> Client, acknowledges handshake
//	        Payload: [status:1][server_version_len:1][server_version:N]
//	        status: 0=ok, 1=version_mismatch, 2=auth_failed
//
//	0x10 - WriteSample:   Client -> Server, single sample
//	        Payload: [study_id_len:1][study_id:N][channel_id:2][sample_index:8][value:4]
//	        value is int32, cast to appropriate type by server
//
//	0x11 - WriteBatch:    Client -> Server, batch of continuous samples
//	                 [data...]
//	        data format depends on data_type (same as pb.WriteBatchRequest)
//
//	0x12 - CreateStudy:   Client -> Server, create study with channels
//	        Payload: [name_len:1][name:N][channels_json_len:4][channels_json:N]
//
//	0x13 - WriteEvents:   Client -> Server, append events to study metadata
//	        Payload: [study_id_len:1][study_id:N][event_count:4][events...]
//
//	0x14 - FlushStudy:    Client -> Server, flush memtable for study
//	        Payload: [study_id_len:1][study_id:N]
//
//	0x20 - HeartbeatReq:  Client -> Server, keepalive
//	        Payload: empty
//	0x21 - HeartbeatResp: Server -> Client, keepalive ack
//	        Payload: empty
//
//	0x30 - Error:         Server -> Client, error notification
//	        Payload: [error_code:1][error_msg_len:2][error_msg:N]
//
//	0xFF - Close:         Either direction, graceful close
//	        Payload: empty
package tcpapi

import (
	"encoding/binary"
	"fmt"
	"io"
)

const MaxFrameSize = 64 << 20 // 64 MiB

// Message types
const (
	MsgHandshakeReq            = uint8(0x01)
	MsgHandshakeResp           = uint8(0x02)
	MsgAuthProof               = uint8(0x03)
	MsgAuthResp                = uint8(0x04)
	MsgWriteSample             = uint8(0x10)
	MsgWriteBatch              = uint8(0x11)
	MsgCreateStudy             = uint8(0x12)
	MsgWriteEvents             = uint8(0x13)
	MsgFlushStudy              = uint8(0x14)
	MsgHeartbeatReq            = uint8(0x20)
	MsgHeartbeatResp           = uint8(0x21)
	MsgListStudiesReq          = uint8(0x40)
	MsgListStudiesResp         = uint8(0x41)
	MsgGetStudyReq             = uint8(0x42)
	MsgGetStudyResp            = uint8(0x43)
	MsgSearchStudiesReq        = uint8(0x44)
	MsgSearchStudiesResp       = uint8(0x45)
	MsgReadBatchReq            = uint8(0x46)
	MsgReadBatchResp           = uint8(0x47)
	MsgReadEventsReq           = uint8(0x48)
	MsgReadEventsResp          = uint8(0x49)
	MsgReadCompressedBatchReq  = uint8(0x4A)
	MsgReadCompressedBatchResp = uint8(0x4B)
	MsgStatsReq                = uint8(0x4C)
	MsgStatsResp               = uint8(0x4D)
	MsgDeleteStudyReq          = uint8(0x4E)
	MsgDeleteStudyResp         = uint8(0x4F)
	MsgUpdateStudyReq          = uint8(0x50)
	MsgUpdateStudyResp         = uint8(0x51)
	MsgQueryChannelReq         = uint8(0x52)
	MsgQueryChannelResp        = uint8(0x53)
	MsgWriteEventsJSON         = uint8(0x54)
	MsgReadEventsJSONReq       = uint8(0x55)
	MsgReadEventsJSONResp      = uint8(0x56)
	MsgError                   = uint8(0x30)
	MsgClose                   = uint8(0xFF)
)

// Handshake status
const (
	HandshakeOK              = uint8(0)
	HandshakeVersionMismatch = uint8(1)
	HandshakeAuthFailed      = uint8(2)
)

// Protocol version (v2 adds query/download messages).
const ProtocolVersion = uint8(2)
const ProtocolVersionMin = uint8(1)

// Frame represents a protocol frame
type Frame struct {
	MsgType uint8
	Payload []byte
}

// ReadFrame reads a complete protobuf-envelope message from the reader.
// Returns io.EOF if the connection is closed gracefully.
func ReadFrame(r io.Reader) (*Frame, error) {
	lenBuf := make([]byte, 4)
	if _, err := io.ReadFull(r, lenBuf); err != nil {
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil, io.EOF
		}
		return nil, fmt.Errorf("read frame length: %w", err)
	}
	frameLen := binary.LittleEndian.Uint32(lenBuf)
	if frameLen == 0 {
		return nil, fmt.Errorf("frame too short: %d", frameLen)
	}
	if frameLen > MaxFrameSize {
		return nil, fmt.Errorf("frame too large: %d > %d", frameLen, MaxFrameSize)
	}
	wire := make([]byte, frameLen)
	if _, err := io.ReadFull(r, wire); err != nil {
		return nil, fmt.Errorf("read frame payload: %w", err)
	}
	return decodeFrameEnvelope(wire)
}

// WriteFrame writes a protobuf-envelope message to the writer.
func WriteFrame(w io.Writer, msgType uint8, payload []byte) error {
	wire := encodeFrameEnvelope(msgType, payload)
	frame := make([]byte, 4+len(wire))
	binary.LittleEndian.PutUint32(frame[:4], uint32(len(wire)))
	copy(frame[4:], wire)
	if _, err := w.Write(frame); err != nil {
		return fmt.Errorf("write frame: %w", err)
	}
	return nil
}

func encodeFrameEnvelope(msgType uint8, payload []byte) []byte {
	out := make([]byte, 0, 12+len(payload))
	out = appendProtoVarintField(out, 1, uint64(ProtocolVersion))
	out = appendProtoVarintField(out, 2, uint64(msgType))
	if len(payload) > 0 {
		out = appendProtoBytesField(out, 4, payload)
	}
	return out
}

func decodeFrameEnvelope(data []byte) (*Frame, error) {
	var (
		msgType uint8
		payload []byte
	)
	for len(data) > 0 {
		fieldNum, wireType, n, err := consumeProtoTag(data)
		if err != nil {
			return nil, err
		}
		data = data[n:]
		switch fieldNum {
		case 1, 2, 3:
			if wireType != 0 {
				return nil, fmt.Errorf("field %d has invalid wire type %d", fieldNum, wireType)
			}
			value, m, err := consumeProtoVarint(data)
			if err != nil {
				return nil, err
			}
			if fieldNum == 2 {
				msgType = uint8(value)
			}
			data = data[m:]
		case 4:
			if wireType != 2 {
				return nil, fmt.Errorf("payload has invalid wire type %d", wireType)
			}
			value, m, err := consumeProtoBytes(data)
			if err != nil {
				return nil, err
			}
			payload = append([]byte(nil), value...)
			data = data[m:]
		default:
			skip, err := consumeUnknownProtoField(data, wireType)
			if err != nil {
				return nil, err
			}
			data = data[skip:]
		}
	}
	if msgType == 0 {
		return nil, fmt.Errorf("envelope missing message type")
	}
	return &Frame{MsgType: msgType, Payload: payload}, nil
}

func appendProtoVarintField(dst []byte, fieldNum int, value uint64) []byte {
	dst = appendProtoUvarint(dst, uint64(fieldNum<<3))
	return appendProtoUvarint(dst, value)
}

func appendProtoBytesField(dst []byte, fieldNum int, value []byte) []byte {
	dst = appendProtoUvarint(dst, uint64(fieldNum<<3|2))
	dst = appendProtoUvarint(dst, uint64(len(value)))
	return append(dst, value...)
}

func appendProtoUvarint(dst []byte, value uint64) []byte {
	for value >= 0x80 {
		dst = append(dst, byte(value)|0x80)
		value >>= 7
	}
	return append(dst, byte(value))
}

func consumeProtoTag(data []byte) (fieldNum int, wireType int, n int, err error) {
	value, n, err := consumeProtoVarint(data)
	if err != nil {
		return 0, 0, 0, err
	}
	return int(value >> 3), int(value & 0x7), n, nil
}

func consumeProtoVarint(data []byte) (uint64, int, error) {
	var value uint64
	for i := 0; i < len(data) && i < 10; i++ {
		b := data[i]
		value |= uint64(b&0x7F) << (7 * i)
		if b < 0x80 {
			return value, i + 1, nil
		}
	}
	return 0, 0, fmt.Errorf("invalid protobuf varint")
}

func consumeProtoBytes(data []byte) ([]byte, int, error) {
	n, m, err := consumeProtoVarint(data)
	if err != nil {
		return nil, 0, err
	}
	total := m + int(n)
	if total > len(data) {
		return nil, 0, fmt.Errorf("truncated protobuf bytes field")
	}
	return data[m:total], total, nil
}

func consumeUnknownProtoField(data []byte, wireType int) (int, error) {
	switch wireType {
	case 0:
		_, n, err := consumeProtoVarint(data)
		return n, err
	case 2:
		_, n, err := consumeProtoBytes(data)
		return n, err
	default:
		return 0, fmt.Errorf("unsupported protobuf wire type %d", wireType)
	}
}

// EncodeHandshakeReq encodes a handshake request (no credentials; auth uses MsgAuthProof).
