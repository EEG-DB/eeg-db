package tcpapi

import (
	"encoding/binary"
	"fmt"
	"math"
)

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
