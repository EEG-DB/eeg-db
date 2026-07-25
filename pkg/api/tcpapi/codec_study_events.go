package tcpapi

import (
	"encoding/binary"
	"fmt"

	"github.com/eegdb/eegdb/pkg/common"
)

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
