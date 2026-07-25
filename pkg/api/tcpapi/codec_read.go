package tcpapi

import (
	"encoding/binary"
	"encoding/json"
	"fmt"

	"github.com/eegdb/eegdb/pkg/common"
)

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
