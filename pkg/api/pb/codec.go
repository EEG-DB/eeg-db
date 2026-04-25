package pb

import (
	"encoding/binary"
	"fmt"
	"math"
)

// MarshalWriteSampleRequest encodes WriteSampleRequest to binary.
// Format: [timestamp:8][value:4] = 12 bytes
func MarshalWriteSampleRequest(req *WriteSampleRequest) []byte {
	buf := make([]byte, 12)
	binary.LittleEndian.PutUint64(buf[0:8], uint64(req.Timestamp))
	binary.LittleEndian.PutUint32(buf[8:12], uint32(req.Value))
	return buf
}

// UnmarshalWriteSampleRequest decodes binary to WriteSampleRequest.
func UnmarshalWriteSampleRequest(data []byte) (*WriteSampleRequest, error) {
	if len(data) < 12 {
		return nil, fmt.Errorf("invalid data length: %d, expected >= 12", len(data))
	}
	return &WriteSampleRequest{
		Timestamp: int64(binary.LittleEndian.Uint64(data[0:8])),
		Value:     int32(binary.LittleEndian.Uint32(data[8:12])),
	}, nil
}

// MarshalWriteSampleResponse encodes WriteSampleResponse to binary.
// Format: [statusLen:4][statusBytes:N]
func MarshalWriteSampleResponse(resp *WriteSampleResponse) []byte {
	statusBytes := []byte(resp.Status)
	buf := make([]byte, 4+len(statusBytes))
	binary.LittleEndian.PutUint32(buf[0:4], uint32(len(statusBytes)))
	copy(buf[4:], statusBytes)
	return buf
}

// UnmarshalWriteSampleResponse decodes binary to WriteSampleResponse.
func UnmarshalWriteSampleResponse(data []byte) (*WriteSampleResponse, error) {
	if len(data) < 4 {
		return nil, fmt.Errorf("invalid data length: %d", len(data))
	}
	statusLen := binary.LittleEndian.Uint32(data[0:4])
	if uint32(len(data)) < 4+statusLen {
		return nil, fmt.Errorf("incomplete status data")
	}
	return &WriteSampleResponse{
		Status: string(data[4 : 4+statusLen]),
	}, nil
}

// MarshalWriteBatchRequest encodes WriteBatchRequest to binary.
// Format: [startTimestamp:8][dataType:1][arrayCount:1]
//         [arrayType:1][arrayLen:4][arrayData...]
//         ... (repeated for each non-empty array)
func MarshalWriteBatchRequest(req *WriteBatchRequest) []byte {
	// Calculate total size
	totalSize := 8 + 1 + 1 // startTimestamp + dataType + arrayCount
	arrayCount := uint8(0)

	if len(req.Int16Data) > 0 {
		arrayCount++
		totalSize += 1 + 4 + len(req.Int16Data)*2
	}
	if len(req.Int24Data) > 0 {
		arrayCount++
		totalSize += 1 + 4 + len(req.Int24Data)*4 // int24 stored in int32
	}
	if len(req.FloatData) > 0 {
		arrayCount++
		totalSize += 1 + 4 + len(req.FloatData)*4
	}
	if len(req.DoubleData) > 0 {
		arrayCount++
		totalSize += 1 + 4 + len(req.DoubleData)*8
	}
	if len(req.Int64Data) > 0 {
		arrayCount++
		totalSize += 1 + 4 + len(req.Int64Data)*8
	}

	buf := make([]byte, totalSize)
	offset := 0

	binary.LittleEndian.PutUint64(buf[offset:offset+8], uint64(req.StartTimestamp))
	offset += 8
	buf[offset] = req.DataType
	offset++
	buf[offset] = arrayCount
	offset++

	// Array type constants
	const (
		arrInt16  = 1
		arrInt24  = 2
		arrFloat  = 3
		arrDouble = 4
		arrInt64  = 5
	)

	if len(req.Int16Data) > 0 {
		buf[offset] = arrInt16
		offset++
		binary.LittleEndian.PutUint32(buf[offset:offset+4], uint32(len(req.Int16Data)))
		offset += 4
		for _, v := range req.Int16Data {
			binary.LittleEndian.PutUint16(buf[offset:offset+2], uint16(v))
			offset += 2
		}
	}
	if len(req.Int24Data) > 0 {
		buf[offset] = arrInt24
		offset++
		binary.LittleEndian.PutUint32(buf[offset:offset+4], uint32(len(req.Int24Data)))
		offset += 4
		for _, v := range req.Int24Data {
			binary.LittleEndian.PutUint32(buf[offset:offset+4], uint32(v))
			offset += 4
		}
	}
	if len(req.FloatData) > 0 {
		buf[offset] = arrFloat
		offset++
		binary.LittleEndian.PutUint32(buf[offset:offset+4], uint32(len(req.FloatData)))
		offset += 4
		for _, v := range req.FloatData {
			binary.LittleEndian.PutUint32(buf[offset:offset+4], math.Float32bits(v))
			offset += 4
		}
	}
	if len(req.DoubleData) > 0 {
		buf[offset] = arrDouble
		offset++
		binary.LittleEndian.PutUint32(buf[offset:offset+4], uint32(len(req.DoubleData)))
		offset += 4
		for _, v := range req.DoubleData {
			binary.LittleEndian.PutUint64(buf[offset:offset+8], math.Float64bits(v))
			offset += 8
		}
	}
	if len(req.Int64Data) > 0 {
		buf[offset] = arrInt64
		offset++
		binary.LittleEndian.PutUint32(buf[offset:offset+4], uint32(len(req.Int64Data)))
		offset += 4
		for _, v := range req.Int64Data {
			binary.LittleEndian.PutUint64(buf[offset:offset+8], uint64(v))
			offset += 8
		}
	}

	return buf
}

// UnmarshalWriteBatchRequest decodes binary to WriteBatchRequest.
func UnmarshalWriteBatchRequest(data []byte) (*WriteBatchRequest, error) {
	if len(data) < 10 {
		return nil, fmt.Errorf("invalid data length: %d, expected >= 10", len(data))
	}

	req := &WriteBatchRequest{}
	offset := 0

	req.StartTimestamp = int64(binary.LittleEndian.Uint64(data[offset : offset+8]))
	offset += 8
	req.DataType = data[offset]
	offset++
	arrayCount := data[offset]
	offset++

	const (
		arrInt16  = 1
		arrInt24  = 2
		arrFloat  = 3
		arrDouble = 4
		arrInt64  = 5
	)

	for i := uint8(0); i < arrayCount; i++ {
		if offset >= len(data) {
			return nil, fmt.Errorf("incomplete array header at offset %d", offset)
		}
		arrType := data[offset]
		offset++
		if offset+4 > len(data) {
			return nil, fmt.Errorf("incomplete array length at offset %d", offset)
		}
		arrLen := int(binary.LittleEndian.Uint32(data[offset : offset+4]))
		offset += 4

		switch arrType {
		case arrInt16:
			expectedEnd := offset + arrLen*2
			if expectedEnd > len(data) {
				return nil, fmt.Errorf("incomplete int16 array data")
			}
			req.Int16Data = make([]int16, arrLen)
			for j := 0; j < arrLen; j++ {
				req.Int16Data[j] = int16(binary.LittleEndian.Uint16(data[offset : offset+2]))
				offset += 2
			}
		case arrInt24:
			expectedEnd := offset + arrLen*4
			if expectedEnd > len(data) {
				return nil, fmt.Errorf("incomplete int24 array data")
			}
			req.Int24Data = make([]int32, arrLen)
			for j := 0; j < arrLen; j++ {
				req.Int24Data[j] = int32(binary.LittleEndian.Uint32(data[offset : offset+4]))
				offset += 4
			}
		case arrFloat:
			expectedEnd := offset + arrLen*4
			if expectedEnd > len(data) {
				return nil, fmt.Errorf("incomplete float array data")
			}
			req.FloatData = make([]float32, arrLen)
			for j := 0; j < arrLen; j++ {
				req.FloatData[j] = math.Float32frombits(binary.LittleEndian.Uint32(data[offset : offset+4]))
				offset += 4
			}
		case arrDouble:
			expectedEnd := offset + arrLen*8
			if expectedEnd > len(data) {
				return nil, fmt.Errorf("incomplete double array data")
			}
			req.DoubleData = make([]float64, arrLen)
			for j := 0; j < arrLen; j++ {
				req.DoubleData[j] = math.Float64frombits(binary.LittleEndian.Uint64(data[offset : offset+8]))
				offset += 8
			}
		case arrInt64:
			expectedEnd := offset + arrLen*8
			if expectedEnd > len(data) {
				return nil, fmt.Errorf("incomplete int64 array data")
			}
			req.Int64Data = make([]int64, arrLen)
			for j := 0; j < arrLen; j++ {
				req.Int64Data[j] = int64(binary.LittleEndian.Uint64(data[offset : offset+8]))
				offset += 8
			}
		default:
			return nil, fmt.Errorf("unknown array type: %d", arrType)
		}
	}

	return req, nil
}

// MarshalWriteBatchResponse encodes WriteBatchResponse to binary.
// Format: [statusLen:4][statusBytes:N][written:4]
func MarshalWriteBatchResponse(resp *WriteBatchResponse) []byte {
	statusBytes := []byte(resp.Status)
	buf := make([]byte, 4+len(statusBytes)+4)
	binary.LittleEndian.PutUint32(buf[0:4], uint32(len(statusBytes)))
	copy(buf[4:], statusBytes)
	binary.LittleEndian.PutUint32(buf[4+len(statusBytes):], uint32(resp.Written))
	return buf
}

// UnmarshalWriteBatchResponse decodes binary to WriteBatchResponse.
func UnmarshalWriteBatchResponse(data []byte) (*WriteBatchResponse, error) {
	if len(data) < 4 {
		return nil, fmt.Errorf("invalid data length: %d", len(data))
	}
	statusLen := binary.LittleEndian.Uint32(data[0:4])
	if uint32(len(data)) < 4+statusLen+4 {
		return nil, fmt.Errorf("incomplete batch response data")
	}
	return &WriteBatchResponse{
		Status:  string(data[4 : 4+statusLen]),
		Written: int32(binary.LittleEndian.Uint32(data[4+statusLen : 4+statusLen+4])),
	}, nil
}
