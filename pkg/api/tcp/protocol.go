// Package tcp implements a binary TCP protocol for high-throughput EEG data ingestion.
//
// Protocol Frame Format:
//
//	+--------+--------+-----------------+----------+--------+
//	| Magic  | Length | Message Type    | Payload  | CRC32  |
//	| 2B     | 4B     | 1B              | N bytes  | 4B     |
//	+--------+--------+-----------------+----------+--------+
//	| "EE"   | uint32 | uint8           | data     | uint32 |
//	+--------+--------+-----------------+----------+--------+
//
// Magic:      "EE" (0x45 0x45) - EEGDB TCP protocol identifier
// Length:     Total frame length including Magic and CRC (so Length >= 2+4+1+4 = 11)
// MsgType:    Message type identifier
// Payload:    Message-specific data (can be 0 bytes)
// CRC32:      IEEE CRC32 of [Length:4][MsgType:1][Payload:N]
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
//	        Payload: [study_id_len:1][study_id:N][channel_id:2][timestamp:8][value:4]
//	        value is int32, cast to appropriate type by server
//
//	0x11 - WriteBatch:    Client -> Server, batch of continuous samples
//	        Payload: [study_id_len:1][study_id:N][channel_id:2]
//	                 [data_type:1][start_timestamp:8][sample_count:4]
//	                 [data...]
//	        data format depends on data_type (same as pb.WriteBatchRequest)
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
package tcp

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
)

const (
	MagicByte1 = 0x45 // 'E'
	MagicByte2 = 0x45 // 'E'
	HeaderSize = 7    // Magic(2) + Length(4) + MsgType(1)
	FooterSize = 4    // CRC32(4)
	MinFrameSize = HeaderSize + FooterSize
)

// Message types
const (
	MsgHandshakeReq  = uint8(0x01)
	MsgHandshakeResp = uint8(0x02)
	MsgWriteSample   = uint8(0x10)
	MsgWriteBatch    = uint8(0x11)
	MsgHeartbeatReq  = uint8(0x20)
	MsgHeartbeatResp = uint8(0x21)
	MsgError         = uint8(0x30)
	MsgClose         = uint8(0xFF)
)

// Handshake status
const (
	HandshakeOK             = uint8(0)
	HandshakeVersionMismatch = uint8(1)
	HandshakeAuthFailed      = uint8(2)
)

// Protocol version
const ProtocolVersion = uint8(1)

// Frame represents a protocol frame
type Frame struct {
	MsgType uint8
	Payload []byte
}

// ReadFrame reads a complete frame from the reader.
// Returns io.EOF if the connection is closed gracefully.
func ReadFrame(r io.Reader) (*Frame, error) {
	// Read magic bytes
	magic := make([]byte, 2)
	if _, err := io.ReadFull(r, magic); err != nil {
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil, io.EOF
		}
		return nil, fmt.Errorf("read magic: %w", err)
	}
	if magic[0] != MagicByte1 || magic[1] != MagicByte2 {
		return nil, fmt.Errorf("invalid magic: %02x %02x", magic[0], magic[1])
	}

	// Read length (4 bytes)
	lenBuf := make([]byte, 4)
	if _, err := io.ReadFull(r, lenBuf); err != nil {
		return nil, fmt.Errorf("read length: %w", err)
	}
	frameLen := binary.LittleEndian.Uint32(lenBuf)
	if frameLen < MinFrameSize {
		return nil, fmt.Errorf("frame too short: %d", frameLen)
	}

	// Read the rest of the frame (msgType + payload + crc)
	// frameLen includes Magic(2) + Length(4) + MsgType(1) + Payload(N) + CRC(4)
	// We've already read Magic(2) + Length(4), so remaining = frameLen - 6
	remaining := int(frameLen) - 6
	if remaining < 0 {
		return nil, fmt.Errorf("invalid frame length: %d", frameLen)
	}
	rest := make([]byte, remaining)
	if _, err := io.ReadFull(r, rest); err != nil {
		return nil, fmt.Errorf("read payload: %w", err)
	}

	msgType := rest[0]
	payloadEnd := len(rest) - FooterSize
	if payloadEnd < 0 {
		return nil, fmt.Errorf("frame too short for crc")
	}
	payload := rest[1:payloadEnd]
	receivedCRC := binary.LittleEndian.Uint32(rest[payloadEnd:])

	// Verify CRC32 over [length:4][msgType:1][payload:N]
	crcData := make([]byte, 4+1+len(payload))
	copy(crcData[0:4], lenBuf)
	crcData[4] = msgType
	copy(crcData[5:], payload)
	calculatedCRC := crc32.ChecksumIEEE(crcData)

	if calculatedCRC != receivedCRC {
		return nil, fmt.Errorf("crc mismatch: calculated=%08x received=%08x", calculatedCRC, receivedCRC)
	}

	return &Frame{MsgType: msgType, Payload: payload}, nil
}

// WriteFrame writes a frame to the writer.
func WriteFrame(w io.Writer, msgType uint8, payload []byte) error {
	// Build CRC data: [length:4][msgType:1][payload:N]
	frameLen := uint32(MinFrameSize + len(payload))
	crcData := make([]byte, 4+1+len(payload))
	binary.LittleEndian.PutUint32(crcData[0:4], frameLen)
	crcData[4] = msgType
	copy(crcData[5:], payload)
	crc := crc32.ChecksumIEEE(crcData)

	// Build full frame
	frame := make([]byte, 2+len(crcData)+4)
	frame[0] = MagicByte1
	frame[1] = MagicByte2
	copy(frame[2:], crcData)
	binary.LittleEndian.PutUint32(frame[2+len(crcData):], crc)

	if _, err := w.Write(frame); err != nil {
		return fmt.Errorf("write frame: %w", err)
	}
	return nil
}

// EncodeHandshakeReq encodes a handshake request.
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

// EncodeHandshakeResp encodes a handshake response.
func EncodeHandshakeResp(status uint8, serverVersion string) []byte {
	verBytes := []byte(serverVersion)
	buf := make([]byte, 1+1+len(verBytes))
	buf[0] = status
	buf[1] = uint8(len(verBytes))
	copy(buf[2:], verBytes)
	return buf
}

// DecodeHandshakeResp decodes a handshake response.
func DecodeHandshakeResp(data []byte) (status uint8, serverVersion string, err error) {
	if len(data) < 2 {
		return 0, "", fmt.Errorf("handshake resp too short")
	}
	status = data[0]
	verLen := int(data[1])
	if len(data) < 2+verLen {
		return 0, "", fmt.Errorf("handshake resp version truncated")
	}
	return status, string(data[2 : 2+verLen]), nil
}

// EncodeWriteSample encodes a single sample write.
func EncodeWriteSample(studyID string, channelID uint16, timestamp int64, value int32) []byte {
	idBytes := []byte(studyID)
	buf := make([]byte, 1+len(idBytes)+2+8+4)
	buf[0] = uint8(len(idBytes))
	copy(buf[1:], idBytes)
	binary.LittleEndian.PutUint16(buf[1+len(idBytes):], channelID)
	binary.LittleEndian.PutUint64(buf[1+len(idBytes)+2:], uint64(timestamp))
	binary.LittleEndian.PutUint32(buf[1+len(idBytes)+2+8:], uint32(value))
	return buf
}

// DecodeWriteSample decodes a single sample write.
func DecodeWriteSample(data []byte) (studyID string, channelID uint16, timestamp int64, value int32, err error) {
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
	timestamp = int64(binary.LittleEndian.Uint64(data[offset : offset+8]))
	offset += 8
	value = int32(binary.LittleEndian.Uint32(data[offset : offset+4]))
	return studyID, channelID, timestamp, value, nil
}

// EncodeWriteBatch encodes a batch write request.
// Data format depends on dataType:
//   - INT16 (0x01): []int16, 2 bytes each
//   - INT24 (0x02): []int32, 4 bytes each (stored in int32)
//   - FLOAT32 (0x03): []float32, 4 bytes each
//   - FLOAT64 (0x04): []float64, 8 bytes each
//   - INT64 (0x05): []int64, 8 bytes each
func EncodeWriteBatch(studyID string, channelID uint16, dataType uint8, startTimestamp int64, data interface{}) ([]byte, error) {
	idBytes := []byte(studyID)
	headerSize := 1 + len(idBytes) + 2 + 1 + 8 + 4 // id_len + id + ch + dtype + start_ts + count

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
			binary.LittleEndian.PutUint32(dataBytes[i*4:], uint32(v))
		}
	case []float64:
		sampleCount = len(d)
		dataBytes = make([]byte, sampleCount*8)
		for i, v := range d {
			binary.LittleEndian.PutUint64(dataBytes[i*8:], uint64(v))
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
	binary.LittleEndian.PutUint64(buf[offset:], uint64(startTimestamp))
	offset += 8
	binary.LittleEndian.PutUint32(buf[offset:], uint32(sampleCount))
	offset += 4
	copy(buf[offset:], dataBytes)

	return buf, nil
}

// DecodeWriteBatch decodes a batch write request.
// Returns the data as []byte which must be interpreted according to dataType.
func DecodeWriteBatch(data []byte) (studyID string, channelID uint16, dataType uint8, startTimestamp int64, sampleCount int, sampleData []byte, err error) {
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
	startTimestamp = int64(binary.LittleEndian.Uint64(data[offset : offset+8]))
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

	return studyID, channelID, dataType, startTimestamp, sampleCount, data[offset : offset+expectedDataLen], nil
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
