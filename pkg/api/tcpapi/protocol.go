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
	"encoding/json"
	"fmt"
	"io"
	"math"

	"github.com/eegdb/eegdb/pkg/common"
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
func EncodeHandshakeReq(clientName string) []byte {
	nameBytes := []byte(clientName)
	buf := make([]byte, 1+1+len(nameBytes))
	buf[0] = ProtocolVersion
	buf[1] = uint8(len(nameBytes))
	copy(buf[2:], nameBytes)
	return buf
}

// DecodeHandshakeReq decodes a handshake request.
func DecodeHandshakeReq(data []byte) (version uint8, clientName string, err error) {
	if len(data) < 2 {
		return 0, "", fmt.Errorf("handshake req too short")
	}
	version = data[0]
	nameLen := int(data[1])
	if len(data) < 2+nameLen {
		return 0, "", fmt.Errorf("handshake req name truncated")
	}
	return version, string(data[2 : 2+nameLen]), nil
}

// EncodeHandshakeResp encodes a handshake response with optional auth nonce.
func EncodeHandshakeResp(status uint8, serverVersion string, nonce []byte) []byte {
	verBytes := []byte(serverVersion)
	buf := make([]byte, 1+1+len(verBytes)+1+len(nonce))
	buf[0] = status
	buf[1] = uint8(len(verBytes))
	copy(buf[2:], verBytes)
	off := 2 + len(verBytes)
	buf[off] = uint8(len(nonce))
	copy(buf[off+1:], nonce)
	return buf
}

// DecodeHandshakeResp decodes a handshake response.
func DecodeHandshakeResp(data []byte) (status uint8, serverVersion string, nonce []byte, err error) {
	if len(data) < 2 {
		return 0, "", nil, fmt.Errorf("handshake resp too short")
	}
	status = data[0]
	verLen := int(data[1])
	if len(data) < 2+verLen {
		return 0, "", nil, fmt.Errorf("handshake resp version truncated")
	}
	serverVersion = string(data[2 : 2+verLen])
	rest := data[2+verLen:]
	if len(rest) == 0 {
		return status, serverVersion, nil, nil
	}
	nonceLen := int(rest[0])
	if len(rest) < 1+nonceLen {
		return 0, "", nil, fmt.Errorf("handshake resp nonce truncated")
	}
	if nonceLen > 0 {
		nonce = append([]byte(nil), rest[1:1+nonceLen]...)
	}
	return status, serverVersion, nonce, nil
}

const authProofSize = 32

// EncodeAuthProof encodes token name + proof (SHA256, 32 bytes).
func EncodeAuthProof(tokenName string, proof []byte) ([]byte, error) {
	if len(proof) != authProofSize {
		return nil, fmt.Errorf("proof must be %d bytes", authProofSize)
	}
	name := []byte(tokenName)
	buf := make([]byte, 1+len(name)+authProofSize)
	buf[0] = uint8(len(name))
	copy(buf[1:], name)
	copy(buf[1+len(name):], proof)
	return buf, nil
}

// DecodeAuthProof decodes token name + proof.
func DecodeAuthProof(data []byte) (tokenName string, proof []byte, err error) {
	if len(data) < 1+authProofSize {
		return "", nil, fmt.Errorf("auth proof too short")
	}
	nameLen := int(data[0])
	if len(data) < 1+nameLen+authProofSize {
		return "", nil, fmt.Errorf("auth proof name truncated")
	}
	tokenName = string(data[1 : 1+nameLen])
	proof = append([]byte(nil), data[1+nameLen:1+nameLen+authProofSize]...)
	return tokenName, proof, nil
}

// EncodeAuthResp encodes auth proof result.
func EncodeAuthResp(status uint8) []byte {
	return []byte{status}
}

// DecodeAuthResp decodes auth proof result (0=ok).
func DecodeAuthResp(data []byte) (status uint8, err error) {
	if len(data) < 1 {
		return 0, fmt.Errorf("auth resp too short")
	}
	return data[0], nil
}

// EncodeWriteSample encodes a single sample write.
func EncodeWriteSample(studyID string, channelID uint16, sampleIndex uint64, value int32) []byte {
	idBytes := []byte(studyID)
	buf := make([]byte, 1+len(idBytes)+2+8+4)
	buf[0] = uint8(len(idBytes))
	copy(buf[1:], idBytes)
	binary.LittleEndian.PutUint16(buf[1+len(idBytes):], channelID)
	binary.LittleEndian.PutUint64(buf[1+len(idBytes)+2:], sampleIndex)
	binary.LittleEndian.PutUint32(buf[1+len(idBytes)+2+8:], uint32(value))
	return buf
}

// DecodeWriteSample decodes a single sample write.
func DecodeWriteSample(data []byte) (studyID string, channelID uint16, sampleIndex uint64, value int32, err error) {
	if len(data) < 1+2+8+4 {
		return "", 0, 0, 0, fmt.Errorf("write sample too short")
	}
	idLen := int(data[0])
	if len(data) < 1+idLen+2+8+4 {
		return "", 0, 0, 0, fmt.Errorf("write sample study id truncated")
	}
	studyID = string(data[1 : 1+idLen])
	offset := 1 + idLen
	channelID = binary.LittleEndian.Uint16(data[offset : offset+2])
	offset += 2
	sampleIndex = binary.LittleEndian.Uint64(data[offset : offset+8])
	offset += 8
	value = int32(binary.LittleEndian.Uint32(data[offset : offset+4]))
	return studyID, channelID, sampleIndex, value, nil
}

// EncodeWriteBatch encodes a batch write request.
// Data format depends on dataType:
//   - INT16 (0x01): []int16, 2 bytes each
//   - INT24 (0x02): []int32, 4 bytes each (stored in int32)
//   - FLOAT32 (0x03): []float32, 4 bytes each
//   - FLOAT64 (0x04): []float64, 8 bytes each
//   - INT64 (0x05): []int64, 8 bytes each
func EncodeWriteBatch(studyID string, channelID uint16, dataType uint8, startIndex uint64, data interface{}) ([]byte, error) {
	idBytes := []byte(studyID)
	headerSize := 1 + len(idBytes) + 2 + 1 + 8 + 4 // id_len + id + ch + dtype + start_idx + count

	var sampleCount int
	var dataBytes []byte

	switch d := data.(type) {
	case []int16:
		sampleCount = len(d)
		dataBytes = make([]byte, sampleCount*2)
		for i, v := range d {
			binary.LittleEndian.PutUint16(dataBytes[i*2:], uint16(v))
		}
	case []int32:
		sampleCount = len(d)
		dataBytes = make([]byte, sampleCount*4)
		for i, v := range d {
			binary.LittleEndian.PutUint32(dataBytes[i*4:], uint32(v))
		}
	case []float32:
		sampleCount = len(d)
		dataBytes = make([]byte, sampleCount*4)
		for i, v := range d {
			binary.LittleEndian.PutUint32(dataBytes[i*4:], math.Float32bits(v))
		}
	case []float64:
		sampleCount = len(d)
		dataBytes = make([]byte, sampleCount*8)
		for i, v := range d {
			binary.LittleEndian.PutUint64(dataBytes[i*8:], math.Float64bits(v))
		}
	case []int64:
		sampleCount = len(d)
		dataBytes = make([]byte, sampleCount*8)
		for i, v := range d {
			binary.LittleEndian.PutUint64(dataBytes[i*8:], uint64(v))
		}
	default:
		return nil, fmt.Errorf("unsupported data type: %T", data)
	}

	buf := make([]byte, headerSize+len(dataBytes))
	buf[0] = uint8(len(idBytes))
	copy(buf[1:], idBytes)
	offset := 1 + len(idBytes)
	binary.LittleEndian.PutUint16(buf[offset:], channelID)
	offset += 2
	buf[offset] = dataType
	offset++
	binary.LittleEndian.PutUint64(buf[offset:], startIndex)
	offset += 8
	binary.LittleEndian.PutUint32(buf[offset:], uint32(sampleCount))
	offset += 4
	copy(buf[offset:], dataBytes)

	return buf, nil
}

// DecodeWriteBatch decodes a batch write request.
// Returns the data as []byte which must be interpreted according to dataType.
func DecodeWriteBatch(data []byte) (studyID string, channelID uint16, dataType uint8, startIndex uint64, sampleCount int, sampleData []byte, err error) {
	if len(data) < 1+2+1+8+4 {
		return "", 0, 0, 0, 0, nil, fmt.Errorf("write batch too short")
	}
	idLen := int(data[0])
	if len(data) < 1+idLen+2+1+8+4 {
		return "", 0, 0, 0, 0, nil, fmt.Errorf("write batch study id truncated")
	}
	studyID = string(data[1 : 1+idLen])
	offset := 1 + idLen
	channelID = binary.LittleEndian.Uint16(data[offset : offset+2])
	offset += 2
	dataType = data[offset]
	offset++
	startIndex = binary.LittleEndian.Uint64(data[offset : offset+8])
	offset += 8
	sampleCount = int(binary.LittleEndian.Uint32(data[offset : offset+4]))
	offset += 4

	// Calculate expected data size
	var bytesPerSample int
	switch dataType {
	case 0x01:
		bytesPerSample = 2
	case 0x02, 0x03:
		bytesPerSample = 4
	case 0x04, 0x05:
		bytesPerSample = 8
	default:
		return "", 0, 0, 0, 0, nil, fmt.Errorf("unknown data type: %d", dataType)
	}

	expectedDataLen := sampleCount * bytesPerSample
	if len(data) < offset+expectedDataLen {
		return "", 0, 0, 0, 0, nil, fmt.Errorf("write batch data truncated")
	}

	return studyID, channelID, dataType, startIndex, sampleCount, data[offset : offset+expectedDataLen], nil
}

// EncodeError encodes an error message.
func EncodeError(code uint8, msg string) []byte {
	msgBytes := []byte(msg)
	buf := make([]byte, 1+2+len(msgBytes))
	buf[0] = code
	binary.LittleEndian.PutUint16(buf[1:], uint16(len(msgBytes)))
	copy(buf[3:], msgBytes)
	return buf
}

// DecodeError decodes an error message.
func DecodeError(data []byte) (code uint8, msg string, err error) {
	if len(data) < 3 {
		return 0, "", fmt.Errorf("error msg too short")
	}
	code = data[0]
	msgLen := int(binary.LittleEndian.Uint16(data[1:3]))
	if len(data) < 3+msgLen {
		return 0, "", fmt.Errorf("error msg truncated")
	}
	return code, string(data[3 : 3+msgLen]), nil
}

// EncodeCreateStudy encodes a create-study request.
// attrsJSON may be nil or empty; it is a JSON object matching common.StudyAttrs.
func EncodeCreateStudy(name string, channelsJSON, attrsJSON []byte) []byte {
	return EncodeCreateStudyWithSource(name, channelsJSON, attrsJSON, nil)
}

// EncodeCreateStudyWithSource encodes a create-study request with optional
// source_file JSON metadata matching common.SourceFileMetadata.
func EncodeCreateStudyWithSource(name string, channelsJSON, attrsJSON, sourceFileJSON []byte) []byte {
	nameBytes := []byte(name)
	buf := make([]byte, 1+len(nameBytes)+4+len(channelsJSON)+4+len(attrsJSON)+4+len(sourceFileJSON))
	buf[0] = uint8(len(nameBytes))
	copy(buf[1:], nameBytes)
	offset := 1 + len(nameBytes)
	binary.LittleEndian.PutUint32(buf[offset:], uint32(len(channelsJSON)))
	offset += 4
	copy(buf[offset:], channelsJSON)
	offset += len(channelsJSON)
	binary.LittleEndian.PutUint32(buf[offset:], uint32(len(attrsJSON)))
	offset += 4
	copy(buf[offset:], attrsJSON)
	offset += len(attrsJSON)
	binary.LittleEndian.PutUint32(buf[offset:], uint32(len(sourceFileJSON)))
	offset += 4
	copy(buf[offset:], sourceFileJSON)
	return buf
}

// DecodeCreateStudy decodes a create-study request.
func DecodeCreateStudy(data []byte) (name string, channelsJSON, attrsJSON []byte, err error) {
	name, channelsJSON, attrsJSON, _, err = DecodeCreateStudyWithSource(data)
	return name, channelsJSON, attrsJSON, err
}

// DecodeCreateStudyWithSource decodes a create-study request with optional source_file metadata.
func DecodeCreateStudyWithSource(data []byte) (name string, channelsJSON, attrsJSON, sourceFileJSON []byte, err error) {
	if len(data) < 1+4 {
		return "", nil, nil, nil, fmt.Errorf("create study too short")
	}
	nameLen := int(data[0])
	if len(data) < 1+nameLen+4 {
		return "", nil, nil, nil, fmt.Errorf("create study name truncated")
	}
	name = string(data[1 : 1+nameLen])
	offset := 1 + nameLen
	jsonLen := int(binary.LittleEndian.Uint32(data[offset : offset+4]))
	offset += 4
	if len(data) < offset+jsonLen {
		return "", nil, nil, nil, fmt.Errorf("create study channels truncated")
	}
	channelsJSON = data[offset : offset+jsonLen]
	offset += jsonLen
	if len(data) == offset {
		return name, channelsJSON, nil, nil, nil
	}
	if len(data) < offset+4 {
		return "", nil, nil, nil, fmt.Errorf("create study attrs truncated")
	}
	attrsLen := int(binary.LittleEndian.Uint32(data[offset : offset+4]))
	offset += 4
	if len(data) < offset+attrsLen {
		return "", nil, nil, nil, fmt.Errorf("create study attrs payload truncated")
	}
	attrsJSON = data[offset : offset+attrsLen]
	offset += attrsLen
	if len(data) == offset {
		return name, channelsJSON, attrsJSON, nil, nil
	}
	if len(data) < offset+4 {
		return "", nil, nil, nil, fmt.Errorf("create study source_file truncated")
	}
	sourceLen := int(binary.LittleEndian.Uint32(data[offset : offset+4]))
	offset += 4
	if len(data) < offset+sourceLen {
		return "", nil, nil, nil, fmt.Errorf("create study source_file payload truncated")
	}
	return name, channelsJSON, attrsJSON, data[offset : offset+sourceLen], nil
}

// EncodeWriteEvents encodes an event batch for a study.
func EncodeWriteEvents(studyID string, events []byte) []byte {
	idBytes := []byte(studyID)
	buf := make([]byte, 1+len(idBytes)+4+len(events))
	buf[0] = uint8(len(idBytes))
	copy(buf[1:], idBytes)
	offset := 1 + len(idBytes)
	binary.LittleEndian.PutUint32(buf[offset:], uint32(len(events)))
	copy(buf[offset+4:], events)
	return buf
}

// DecodeWriteEvents decodes a write-events request.
func DecodeWriteEvents(data []byte) (studyID string, events []byte, err error) {
	if len(data) < 1+4 {
		return "", nil, fmt.Errorf("write events too short")
	}
	idLen := int(data[0])
	if len(data) < 1+idLen+4 {
		return "", nil, fmt.Errorf("write events study id truncated")
	}
	studyID = string(data[1 : 1+idLen])
	offset := 1 + idLen
	eventLen := int(binary.LittleEndian.Uint32(data[offset : offset+4]))
	offset += 4
	if len(data) < offset+eventLen {
		return "", nil, fmt.Errorf("write events payload truncated")
	}
	return studyID, data[offset : offset+eventLen], nil
}

// EncodeWriteEventsJSON encodes a full-schema event batch as JSON.
// The JSON payload should match {"events":[common.Event...]}.
func EncodeWriteEventsJSON(studyID string, eventsJSON []byte) []byte {
	return EncodeWriteEvents(studyID, eventsJSON)
}

// DecodeWriteEventsJSON decodes a full-schema event batch JSON payload.
func DecodeWriteEventsJSON(data []byte) (studyID string, eventsJSON []byte, err error) {
	return DecodeWriteEvents(data)
}

// EncodeFlushStudy encodes a flush-study request.
func EncodeFlushStudy(studyID string) []byte {
	idBytes := []byte(studyID)
	buf := make([]byte, 1+len(idBytes))
	buf[0] = uint8(len(idBytes))
	copy(buf[1:], idBytes)
	return buf
}

// DecodeFlushStudy decodes a flush-study request.
func DecodeFlushStudy(data []byte) (studyID string, err error) {
	if len(data) < 1 {
		return "", fmt.Errorf("flush study too short")
	}
	idLen := int(data[0])
	if len(data) < 1+idLen {
		return "", fmt.Errorf("flush study id truncated")
	}
	return string(data[1 : 1+idLen]), nil
}

// EncodeCreateStudyResp encodes a create-study response with assigned study ID.
func EncodeCreateStudyResp(studyID string) []byte {
	idBytes := []byte(studyID)
	buf := make([]byte, 1+len(idBytes))
	buf[0] = uint8(len(idBytes))
	copy(buf[1:], idBytes)
	return buf
}

// DecodeCreateStudyResp decodes a create-study response.
func DecodeCreateStudyResp(data []byte) (studyID string, err error) {
	if len(data) < 1 {
		return "", fmt.Errorf("create study resp too short")
	}
	idLen := int(data[0])
	if len(data) < 1+idLen {
		return "", fmt.Errorf("create study resp id truncated")
	}
	return string(data[1 : 1+idLen]), nil
}

// EncodeEventsList encodes events using the SSTable event wire format.
func EncodeEventsList(events []common.Event) ([]byte, error) {
	var size int
	for _, e := range events {
		size += 8 + 8 + 2 + 2 + len(e.Code) + 2 + len(e.Description)
	}
	out := make([]byte, 0, size)
	for _, e := range events {
		if len(e.Code) > 0xFFFF || len(e.Description) > 0xFFFF {
			return nil, fmt.Errorf("event string too long")
		}
		buf := make([]byte, 22+len(e.Code)+len(e.Description))
		binary.LittleEndian.PutUint64(buf[0:8], uint64(e.Onset))
		binary.LittleEndian.PutUint64(buf[8:16], uint64(e.Duration))
		binary.LittleEndian.PutUint16(buf[16:18], e.ChannelID)
		binary.LittleEndian.PutUint16(buf[18:20], uint16(len(e.Code)))
		off := 20
		copy(buf[off:], e.Code)
		off += len(e.Code)
		binary.LittleEndian.PutUint16(buf[off:off+2], uint16(len(e.Description)))
		off += 2
		copy(buf[off:], e.Description)
		out = append(out, buf...)
	}
	return out, nil
}

// DecodeEventsList decodes events from SSTable wire format.
func DecodeEventsList(data []byte) ([]common.Event, error) {
	var events []common.Event
	off := 0
	for off+20 <= len(data) {
		e := common.Event{
			Onset:     int64(binary.LittleEndian.Uint64(data[off : off+8])),
			Duration:  int64(binary.LittleEndian.Uint64(data[off+8 : off+16])),
			ChannelID: binary.LittleEndian.Uint16(data[off+16 : off+18]),
		}
		codeLen := int(binary.LittleEndian.Uint16(data[off+18 : off+20]))
		off += 20
		if off+codeLen > len(data) {
			return nil, fmt.Errorf("truncated event code")
		}
		e.Code = string(data[off : off+codeLen])
		off += codeLen
		if off+2 > len(data) {
			return nil, fmt.Errorf("truncated event desc len")
		}
		descLen := int(binary.LittleEndian.Uint16(data[off : off+2]))
		off += 2
		if off+descLen > len(data) {
			return nil, fmt.Errorf("truncated event desc")
		}
		e.Description = string(data[off : off+descLen])
		off += descLen
		events = append(events, e)
	}
	if off != len(data) {
		return nil, fmt.Errorf("trailing event bytes")
	}
	return events, nil
}

// EncodeJSONPayload wraps JSON bytes with a 4-byte little-endian length prefix.
func EncodeJSONPayload(json []byte) []byte {
	out := make([]byte, 4+len(json))
	binary.LittleEndian.PutUint32(out[0:4], uint32(len(json)))
	copy(out[4:], json)
	return out
}

// DecodeJSONPayload extracts JSON from a length-prefixed payload.
func DecodeJSONPayload(data []byte) ([]byte, error) {
	if len(data) < 4 {
		return nil, fmt.Errorf("json payload too short")
	}
	n := int(binary.LittleEndian.Uint32(data[0:4]))
	if n < 0 || 4+n > len(data) {
		return nil, fmt.Errorf("invalid json payload length")
	}
	return data[4 : 4+n], nil
}

// EncodeStudyIDReq encodes a study_id-only request payload.
func EncodeStudyIDReq(studyID string) []byte {
	id := []byte(studyID)
	out := make([]byte, 1+len(id))
	out[0] = uint8(len(id))
	copy(out[1:], id)
	return out
}

// DecodeStudyIDReq decodes a study_id-only request payload.
func DecodeStudyIDReq(data []byte) (string, error) {
	if len(data) < 1 {
		return "", fmt.Errorf("study id req too short")
	}
	idLen := int(data[0])
	if 1+idLen > len(data) {
		return "", fmt.Errorf("truncated study id")
	}
	return string(data[1 : 1+idLen]), nil
}

// EncodeSearchStudiesReq encodes attrs JSON for SearchStudies.
func EncodeSearchStudiesReq(attrsJSON []byte) []byte {
	return EncodeJSONPayload(attrsJSON)
}

// DecodeSearchStudiesReq decodes attrs JSON from SearchStudies request.
func DecodeSearchStudiesReq(data []byte) ([]byte, error) {
	return DecodeJSONPayload(data)
}

// DecodeReadBatchReq decodes a read batch request (header only, no sample data).
func DecodeReadBatchReq(data []byte) (studyID string, channelID uint16, dataType uint8, startIndex uint64, sampleCount uint32, err error) {
	if len(data) < 1+2+1+8+4 {
		return "", 0, 0, 0, 0, fmt.Errorf("read batch req too short")
	}
	idLen := int(data[0])
	if 1+idLen+2+1+8+4 > len(data) {
		return "", 0, 0, 0, 0, fmt.Errorf("truncated read batch header")
	}
	studyID = string(data[1 : 1+idLen])
	off := 1 + idLen
	channelID = binary.LittleEndian.Uint16(data[off : off+2])
	off += 2
	dataType = data[off]
	off++
	startIndex = binary.LittleEndian.Uint64(data[off : off+8])
	off += 8
	sampleCount = binary.LittleEndian.Uint32(data[off : off+4])
	return studyID, channelID, dataType, startIndex, sampleCount, nil
}

// EncodeReadBatchReq encodes a read batch request.
func EncodeReadBatchReq(studyID string, channelID uint16, dataType uint8, startIndex uint64, sampleCount uint32) []byte {
	id := []byte(studyID)
	out := make([]byte, 1+len(id)+2+1+8+4)
	out[0] = uint8(len(id))
	copy(out[1:], id)
	off := 1 + len(id)
	binary.LittleEndian.PutUint16(out[off:off+2], channelID)
	off += 2
	out[off] = dataType
	off++
	binary.LittleEndian.PutUint64(out[off:off+8], uint64(startIndex))
	off += 8
	binary.LittleEndian.PutUint32(out[off:off+4], sampleCount)
	return out
}

// DecodeReadCompressedBatchReq decodes a compressed read batch request.
func DecodeReadCompressedBatchReq(data []byte) (studyID string, channelID uint16, dataType uint8, startIndex uint64, sampleCount uint32, codec uint8, err error) {
	if len(data) < 1+2+1+8+4+1 {
		return "", 0, 0, 0, 0, 0, fmt.Errorf("read compressed batch req too short")
	}
	idLen := int(data[0])
	if 1+idLen+2+1+8+4+1 > len(data) {
		return "", 0, 0, 0, 0, 0, fmt.Errorf("truncated read compressed batch header")
	}
	studyID = string(data[1 : 1+idLen])
	off := 1 + idLen
	channelID = binary.LittleEndian.Uint16(data[off : off+2])
	off += 2
	dataType = data[off]
	off++
	startIndex = binary.LittleEndian.Uint64(data[off : off+8])
	off += 8
	sampleCount = binary.LittleEndian.Uint32(data[off : off+4])
	off += 4
	codec = data[off]
	return studyID, channelID, dataType, startIndex, sampleCount, codec, nil
}

// EncodeReadCompressedBatchReq encodes a compressed read batch request.
func EncodeReadCompressedBatchReq(studyID string, channelID uint16, dataType uint8, startIndex uint64, sampleCount uint32, codec uint8) []byte {
	id := []byte(studyID)
	out := make([]byte, 1+len(id)+2+1+8+4+1)
	out[0] = uint8(len(id))
	copy(out[1:], id)
	off := 1 + len(id)
	binary.LittleEndian.PutUint16(out[off:off+2], channelID)
	off += 2
	out[off] = dataType
	off++
	binary.LittleEndian.PutUint64(out[off:off+8], startIndex)
	off += 8
	binary.LittleEndian.PutUint32(out[off:off+4], sampleCount)
	off += 4
	out[off] = codec
	return out
}

// EncodeReadCompressedBatchResp encodes compressed read batch response.
func EncodeReadCompressedBatchResp(studyID string, channelID uint16, dataType uint8, startIndex uint64, sampleCount uint32, algo uint8, payload []byte) []byte {
	id := []byte(studyID)
	out := make([]byte, 1+len(id)+2+1+8+4+1+4+len(payload))
	out[0] = uint8(len(id))
	copy(out[1:], id)
	off := 1 + len(id)
	binary.LittleEndian.PutUint16(out[off:off+2], channelID)
	off += 2
	out[off] = dataType
	off++
	binary.LittleEndian.PutUint64(out[off:off+8], startIndex)
	off += 8
	binary.LittleEndian.PutUint32(out[off:off+4], sampleCount)
	off += 4
	out[off] = algo
	off++
	binary.LittleEndian.PutUint32(out[off:off+4], uint32(len(payload)))
	off += 4
	copy(out[off:], payload)
	return out
}

// DecodeReadCompressedBatchResp decodes compressed read batch response.
func DecodeReadCompressedBatchResp(data []byte) (studyID string, channelID uint16, dataType uint8, startIndex uint64, sampleCount uint32, algo uint8, payload []byte, err error) {
	if len(data) < 1+2+1+8+4+1+4 {
		return "", 0, 0, 0, 0, 0, nil, fmt.Errorf("read compressed batch resp too short")
	}
	idLen := int(data[0])
	if 1+idLen+2+1+8+4+1+4 > len(data) {
		return "", 0, 0, 0, 0, 0, nil, fmt.Errorf("truncated read compressed batch resp header")
	}
	studyID = string(data[1 : 1+idLen])
	off := 1 + idLen
	channelID = binary.LittleEndian.Uint16(data[off : off+2])
	off += 2
	dataType = data[off]
	off++
	startIndex = binary.LittleEndian.Uint64(data[off : off+8])
	off += 8
	sampleCount = binary.LittleEndian.Uint32(data[off : off+4])
	off += 4
	algo = data[off]
	off++
	payloadLen := int(binary.LittleEndian.Uint32(data[off : off+4]))
	off += 4
	if payloadLen < 0 || off+payloadLen > len(data) {
		return "", 0, 0, 0, 0, 0, nil, fmt.Errorf("truncated compressed payload")
	}
	return studyID, channelID, dataType, startIndex, sampleCount, algo, data[off : off+payloadLen], nil
}

// EncodeReadBatchResp encodes read batch response (same layout as WriteBatch payload).
func EncodeReadBatchResp(studyID string, channelID uint16, dataType uint8, startIndex uint64, data interface{}) ([]byte, error) {
	return EncodeWriteBatch(studyID, channelID, dataType, startIndex, data)
}

// EncodeReadEventsReq encodes read events request with optional filter JSON.
func EncodeReadEventsReq(studyID string, filterJSON []byte) []byte {
	id := []byte(studyID)
	out := make([]byte, 1+len(id)+4+len(filterJSON))
	out[0] = uint8(len(id))
	copy(out[1:], id)
	off := 1 + len(id)
	binary.LittleEndian.PutUint32(out[off:off+4], uint32(len(filterJSON)))
	off += 4
	copy(out[off:], filterJSON)
	return out
}

// DecodeReadEventsReq decodes read events request.
func DecodeReadEventsReq(data []byte) (studyID string, filterJSON []byte, err error) {
	if len(data) < 1 {
		return "", nil, fmt.Errorf("read events req too short")
	}
	idLen := int(data[0])
	if 1+idLen+4 > len(data) {
		return "", nil, fmt.Errorf("truncated read events header")
	}
	studyID = string(data[1 : 1+idLen])
	off := 1 + idLen
	filterLen := int(binary.LittleEndian.Uint32(data[off : off+4]))
	off += 4
	if off+filterLen > len(data) {
		return "", nil, fmt.Errorf("truncated read events filter")
	}
	if filterLen > 0 {
		filterJSON = data[off : off+filterLen]
	}
	return studyID, filterJSON, nil
}

// EncodeReadEventsResp encodes events using the same wire format as WriteEvents body.
func EncodeReadEventsResp(events []common.Event) ([]byte, error) {
	return EncodeEventsList(events)
}

// EncodeReadEventsJSONReq encodes a read-events JSON request with optional filter JSON.
func EncodeReadEventsJSONReq(studyID string, filterJSON []byte) []byte {
	return EncodeReadEventsReq(studyID, filterJSON)
}

// DecodeReadEventsJSONReq decodes a read-events JSON request.
func DecodeReadEventsJSONReq(data []byte) (studyID string, filterJSON []byte, err error) {
	return DecodeReadEventsReq(data)
}

// EncodeReadEventsJSONResp encodes full-schema events as a length-prefixed JSON payload.
func EncodeReadEventsJSONResp(events []common.Event) ([]byte, error) {
	payload, err := json.Marshal(struct {
		Events []common.Event `json:"events"`
		Count  int            `json:"count"`
	}{Events: events, Count: len(events)})
	if err != nil {
		return nil, err
	}
	return EncodeJSONPayload(payload), nil
}
