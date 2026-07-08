package pb

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
)

// MarshalWriteSampleRequest encodes WriteSampleRequest to binary.
// Format: [sample_index:8][value:4] = 12 bytes
func MarshalWriteSampleRequest(req *WriteSampleRequest) []byte {
	buf := make([]byte, 12)
	binary.LittleEndian.PutUint64(buf[0:8], req.SampleIndex)
	binary.LittleEndian.PutUint32(buf[8:12], uint32(req.Value))
	return buf
}

// UnmarshalWriteSampleRequest decodes binary to WriteSampleRequest.
func UnmarshalWriteSampleRequest(data []byte) (*WriteSampleRequest, error) {
	if len(data) < 12 {
		return nil, fmt.Errorf("invalid data length: %d, expected >= 12", len(data))
	}
	return &WriteSampleRequest{
		SampleIndex: binary.LittleEndian.Uint64(data[0:8]),
		Value:       int32(binary.LittleEndian.Uint32(data[8:12])),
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
//
//	[arrayType:1][arrayLen:4][arrayData...]
//	... (repeated for each non-empty array)
func MarshalWriteBatchRequest(req *WriteBatchRequest) []byte {
	// Calculate total size
	totalSize := 8 + 1 + 1 // startIndex + dataType + arrayCount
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

	binary.LittleEndian.PutUint64(buf[offset:offset+8], req.StartIndex)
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

	req.StartIndex = binary.LittleEndian.Uint64(data[offset : offset+8])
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

func MarshalStatsRequest(_ *StatsRequest) []byte { return nil }

func UnmarshalStatsRequest(data []byte) (*StatsRequest, error) {
	if len(data) != 0 {
		return nil, fmt.Errorf("stats request should be empty")
	}
	return &StatsRequest{}, nil
}

func MarshalStatsResponse(resp *StatsResponse) []byte {
	var out []byte
	if len(resp.DbJSON) > 0 {
		out = appendPBBytes(out, 1, resp.DbJSON)
	}
	if len(resp.TcpJSON) > 0 {
		out = appendPBBytes(out, 2, resp.TcpJSON)
	}
	return out
}

func UnmarshalStatsResponse(data []byte) (*StatsResponse, error) {
	resp := &StatsResponse{}
	for len(data) > 0 {
		field, wire, n, err := consumePBTag(data)
		if err != nil {
			return nil, err
		}
		data = data[n:]
		switch field {
		case 1:
			if wire != 2 {
				return nil, fmt.Errorf("db_json wire type %d", wire)
			}
			v, m, err := consumePBBytes(data)
			if err != nil {
				return nil, err
			}
			resp.DbJSON = append([]byte(nil), v...)
			data = data[m:]
		case 2:
			if wire != 2 {
				return nil, fmt.Errorf("tcp_json wire type %d", wire)
			}
			v, m, err := consumePBBytes(data)
			if err != nil {
				return nil, err
			}
			resp.TcpJSON = append([]byte(nil), v...)
			data = data[m:]
		default:
			skip, err := skipPBField(data, wire)
			if err != nil {
				return nil, err
			}
			data = data[skip:]
		}
	}
	return resp, nil
}

func MarshalDeleteStudyRequest(req *DeleteStudyRequest) []byte {
	return appendPBString(nil, 1, req.StudyID)
}

func UnmarshalDeleteStudyRequest(data []byte) (*DeleteStudyRequest, error) {
	req := &DeleteStudyRequest{}
	for len(data) > 0 {
		field, wire, n, err := consumePBTag(data)
		if err != nil {
			return nil, err
		}
		data = data[n:]
		if field == 1 {
			if wire != 2 {
				return nil, fmt.Errorf("study_id wire type %d", wire)
			}
			v, m, err := consumePBString(data)
			if err != nil {
				return nil, err
			}
			req.StudyID = v
			data = data[m:]
			continue
		}
		skip, err := skipPBField(data, wire)
		if err != nil {
			return nil, err
		}
		data = data[skip:]
	}
	return req, nil
}

func MarshalDeleteStudyResponse(resp *DeleteStudyResponse) []byte {
	var out []byte
	out = appendPBString(out, 1, resp.Status)
	out = appendPBString(out, 2, resp.StudyID)
	return out
}

func UnmarshalDeleteStudyResponse(data []byte) (*DeleteStudyResponse, error) {
	resp := &DeleteStudyResponse{}
	for len(data) > 0 {
		field, wire, n, err := consumePBTag(data)
		if err != nil {
			return nil, err
		}
		data = data[n:]
		switch field {
		case 1:
			v, m, err := consumePBString(data)
			if err != nil {
				return nil, err
			}
			resp.Status = v
			data = data[m:]
		case 2:
			v, m, err := consumePBString(data)
			if err != nil {
				return nil, err
			}
			resp.StudyID = v
			data = data[m:]
		default:
			skip, err := skipPBField(data, wire)
			if err != nil {
				return nil, err
			}
			data = data[skip:]
		}
	}
	return resp, nil
}

func MarshalUpdateStudyRequest(req *UpdateStudyRequest) []byte {
	var out []byte
	out = appendPBString(out, 1, req.StudyID)
	if req.HasName {
		out = appendPBString(out, 2, req.Name)
		out = appendPBBool(out, 3, true)
	}
	if len(req.Attributes) > 0 {
		keys := make([]string, 0, len(req.Attributes))
		for k := range req.Attributes {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			entry := appendPBString(nil, 1, k)
			entry = appendPBString(entry, 2, req.Attributes[k])
			out = appendPBBytes(out, 4, entry)
		}
	}
	if len(req.ChannelsJSON) > 0 {
		out = appendPBBytes(out, 5, req.ChannelsJSON)
	}
	return out
}

func UnmarshalUpdateStudyRequest(data []byte) (*UpdateStudyRequest, error) {
	req := &UpdateStudyRequest{Attributes: map[string]string{}}
	for len(data) > 0 {
		field, wire, n, err := consumePBTag(data)
		if err != nil {
			return nil, err
		}
		data = data[n:]
		switch field {
		case 1:
			v, m, err := consumePBString(data)
			if err != nil {
				return nil, err
			}
			req.StudyID = v
			data = data[m:]
		case 2:
			v, m, err := consumePBString(data)
			if err != nil {
				return nil, err
			}
			req.Name = v
			data = data[m:]
		case 3:
			v, m, err := consumePBBool(data)
			if err != nil {
				return nil, err
			}
			req.HasName = v
			data = data[m:]
		case 4:
			entry, m, err := consumePBBytes(data)
			if err != nil {
				return nil, err
			}
			k, v, err := unmarshalPBStringMapEntry(entry)
			if err != nil {
				return nil, err
			}
			req.Attributes[k] = v
			data = data[m:]
		case 5:
			v, m, err := consumePBBytes(data)
			if err != nil {
				return nil, err
			}
			req.ChannelsJSON = append([]byte(nil), v...)
			data = data[m:]
		default:
			skip, err := skipPBField(data, wire)
			if err != nil {
				return nil, err
			}
			data = data[skip:]
		}
	}
	if len(req.Attributes) == 0 {
		req.Attributes = nil
	}
	return req, nil
}

func MarshalUpdateStudyResponse(resp *UpdateStudyResponse) []byte {
	return appendPBBytes(nil, 1, resp.StudyJSON)
}

func UnmarshalUpdateStudyResponse(data []byte) (*UpdateStudyResponse, error) {
	resp := &UpdateStudyResponse{}
	for len(data) > 0 {
		field, wire, n, err := consumePBTag(data)
		if err != nil {
			return nil, err
		}
		data = data[n:]
		if field == 1 {
			v, m, err := consumePBBytes(data)
			if err != nil {
				return nil, err
			}
			resp.StudyJSON = append([]byte(nil), v...)
			data = data[m:]
			continue
		}
		skip, err := skipPBField(data, wire)
		if err != nil {
			return nil, err
		}
		data = data[skip:]
	}
	return resp, nil
}

func MarshalQueryChannelRequest(req *QueryChannelRequest) []byte {
	var out []byte
	out = appendPBString(out, 1, req.StudyID)
	out = appendPBVarint(out, 2, uint64(req.ChannelID))
	if req.HasStartUS {
		out = appendPBSVarint(out, 3, req.StartUS)
		out = appendPBBool(out, 4, true)
	}
	if req.HasEndUS {
		out = appendPBSVarint(out, 5, req.EndUS)
		out = appendPBBool(out, 6, true)
	}
	if req.HasIdxStart {
		out = appendPBVarint(out, 7, req.IdxStart)
		out = appendPBBool(out, 8, true)
	}
	if req.HasIdxEnd {
		out = appendPBVarint(out, 9, req.IdxEnd)
		out = appendPBBool(out, 10, true)
	}
	if req.Physical {
		out = appendPBBool(out, 11, true)
	}
	if req.HasDownsample {
		out = appendPBSVarint(out, 12, int64(req.Downsample))
		out = appendPBBool(out, 13, true)
	}
	if req.Method != "" {
		out = appendPBString(out, 14, req.Method)
	}
	for _, ref := range req.Reference {
		out = appendPBVarint(out, 15, uint64(ref))
	}
	return out
}

func UnmarshalQueryChannelRequest(data []byte) (*QueryChannelRequest, error) {
	req := &QueryChannelRequest{}
	for len(data) > 0 {
		field, wire, n, err := consumePBTag(data)
		if err != nil {
			return nil, err
		}
		data = data[n:]
		switch field {
		case 1:
			v, m, err := consumePBString(data)
			if err != nil {
				return nil, err
			}
			req.StudyID = v
			data = data[m:]
		case 2:
			v, m, err := consumePBVarint(data)
			if err != nil {
				return nil, err
			}
			req.ChannelID = uint32(v)
			data = data[m:]
		case 3:
			v, m, err := consumePBSVarint(data)
			if err != nil {
				return nil, err
			}
			req.StartUS = v
			data = data[m:]
		case 4:
			v, m, err := consumePBBool(data)
			if err != nil {
				return nil, err
			}
			req.HasStartUS = v
			data = data[m:]
		case 5:
			v, m, err := consumePBSVarint(data)
			if err != nil {
				return nil, err
			}
			req.EndUS = v
			data = data[m:]
		case 6:
			v, m, err := consumePBBool(data)
			if err != nil {
				return nil, err
			}
			req.HasEndUS = v
			data = data[m:]
		case 7:
			v, m, err := consumePBVarint(data)
			if err != nil {
				return nil, err
			}
			req.IdxStart = v
			data = data[m:]
		case 8:
			v, m, err := consumePBBool(data)
			if err != nil {
				return nil, err
			}
			req.HasIdxStart = v
			data = data[m:]
		case 9:
			v, m, err := consumePBVarint(data)
			if err != nil {
				return nil, err
			}
			req.IdxEnd = v
			data = data[m:]
		case 10:
			v, m, err := consumePBBool(data)
			if err != nil {
				return nil, err
			}
			req.HasIdxEnd = v
			data = data[m:]
		case 11:
			v, m, err := consumePBBool(data)
			if err != nil {
				return nil, err
			}
			req.Physical = v
			data = data[m:]
		case 12:
			v, m, err := consumePBSVarint(data)
			if err != nil {
				return nil, err
			}
			req.Downsample = int32(v)
			data = data[m:]
		case 13:
			v, m, err := consumePBBool(data)
			if err != nil {
				return nil, err
			}
			req.HasDownsample = v
			data = data[m:]
		case 14:
			v, m, err := consumePBString(data)
			if err != nil {
				return nil, err
			}
			req.Method = v
			data = data[m:]
		case 15:
			v, m, err := consumePBVarint(data)
			if err != nil {
				return nil, err
			}
			req.Reference = append(req.Reference, uint32(v))
			data = data[m:]
		default:
			skip, err := skipPBField(data, wire)
			if err != nil {
				return nil, err
			}
			data = data[skip:]
		}
	}
	return req, nil
}

func MarshalQueryChannelResponse(resp *QueryChannelResponse) []byte {
	var out []byte
	out = appendPBString(out, 1, resp.StudyID)
	out = appendPBVarint(out, 2, uint64(resp.ChannelID))
	out = appendPBVarint(out, 3, uint64(resp.SampleCount))
	out = appendPBString(out, 4, resp.DataType)
	if resp.Unit != "" {
		out = appendPBString(out, 5, resp.Unit)
	}
	for _, ref := range resp.References {
		out = appendPBVarint(out, 6, uint64(ref))
	}
	if resp.DownsampleFactor != 0 {
		out = appendPBVarint(out, 7, uint64(resp.DownsampleFactor))
	}
	if resp.EffectiveSampleRate != 0 {
		out = appendPBFixed64(out, 8, math.Float64bits(resp.EffectiveSampleRate))
	}
	for _, v := range resp.Int16Samples {
		out = appendPBSVarint(out, 9, int64(v))
	}
	for _, v := range resp.Int24Samples {
		out = appendPBSVarint(out, 10, int64(v))
	}
	for _, v := range resp.Float32Samples {
		out = appendPBFixed32(out, 11, math.Float32bits(v))
	}
	for _, v := range resp.Float64Samples {
		out = appendPBFixed64(out, 12, math.Float64bits(v))
	}
	for _, v := range resp.Int64Samples {
		out = appendPBSVarint(out, 13, v)
	}
	return out
}

func UnmarshalQueryChannelResponse(data []byte) (*QueryChannelResponse, error) {
	resp := &QueryChannelResponse{}
	for len(data) > 0 {
		field, wire, n, err := consumePBTag(data)
		if err != nil {
			return nil, err
		}
		data = data[n:]
		switch field {
		case 1:
			v, m, err := consumePBString(data)
			if err != nil {
				return nil, err
			}
			resp.StudyID = v
			data = data[m:]
		case 2:
			v, m, err := consumePBVarint(data)
			if err != nil {
				return nil, err
			}
			resp.ChannelID = uint32(v)
			data = data[m:]
		case 3:
			v, m, err := consumePBVarint(data)
			if err != nil {
				return nil, err
			}
			resp.SampleCount = uint32(v)
			data = data[m:]
		case 4:
			v, m, err := consumePBString(data)
			if err != nil {
				return nil, err
			}
			resp.DataType = v
			data = data[m:]
		case 5:
			v, m, err := consumePBString(data)
			if err != nil {
				return nil, err
			}
			resp.Unit = v
			data = data[m:]
		case 6:
			v, m, err := consumePBVarint(data)
			if err != nil {
				return nil, err
			}
			resp.References = append(resp.References, uint32(v))
			data = data[m:]
		case 7:
			v, m, err := consumePBVarint(data)
			if err != nil {
				return nil, err
			}
			resp.DownsampleFactor = uint32(v)
			data = data[m:]
		case 8:
			v, m, err := consumePBFixed64(data)
			if err != nil {
				return nil, err
			}
			resp.EffectiveSampleRate = math.Float64frombits(v)
			data = data[m:]
		case 9:
			v, m, err := consumePBSVarint(data)
			if err != nil {
				return nil, err
			}
			resp.Int16Samples = append(resp.Int16Samples, int32(v))
			data = data[m:]
		case 10:
			v, m, err := consumePBSVarint(data)
			if err != nil {
				return nil, err
			}
			resp.Int24Samples = append(resp.Int24Samples, int32(v))
			data = data[m:]
		case 11:
			v, m, err := consumePBFixed32(data)
			if err != nil {
				return nil, err
			}
			resp.Float32Samples = append(resp.Float32Samples, math.Float32frombits(v))
			data = data[m:]
		case 12:
			v, m, err := consumePBFixed64(data)
			if err != nil {
				return nil, err
			}
			resp.Float64Samples = append(resp.Float64Samples, math.Float64frombits(v))
			data = data[m:]
		case 13:
			v, m, err := consumePBSVarint(data)
			if err != nil {
				return nil, err
			}
			resp.Int64Samples = append(resp.Int64Samples, v)
			data = data[m:]
		default:
			skip, err := skipPBField(data, wire)
			if err != nil {
				return nil, err
			}
			data = data[skip:]
		}
	}
	return resp, nil
}

func appendPBVarint(dst []byte, field int, value uint64) []byte {
	dst = appendPBTag(dst, field, 0)
	return appendPBUvarint(dst, value)
}

func appendPBSVarint(dst []byte, field int, value int64) []byte {
	return appendPBVarint(dst, field, encodeZigZag64(value))
}

func appendPBBool(dst []byte, field int, value bool) []byte {
	if value {
		return appendPBVarint(dst, field, 1)
	}
	return appendPBVarint(dst, field, 0)
}

func appendPBString(dst []byte, field int, value string) []byte {
	return appendPBBytes(dst, field, []byte(value))
}

func appendPBBytes(dst []byte, field int, value []byte) []byte {
	dst = appendPBTag(dst, field, 2)
	dst = appendPBUvarint(dst, uint64(len(value)))
	return append(dst, value...)
}

func appendPBFixed32(dst []byte, field int, value uint32) []byte {
	dst = appendPBTag(dst, field, 5)
	buf := make([]byte, 4)
	binary.LittleEndian.PutUint32(buf, value)
	return append(dst, buf...)
}

func appendPBFixed64(dst []byte, field int, value uint64) []byte {
	dst = appendPBTag(dst, field, 1)
	buf := make([]byte, 8)
	binary.LittleEndian.PutUint64(buf, value)
	return append(dst, buf...)
}

func appendPBTag(dst []byte, field int, wire int) []byte {
	return appendPBUvarint(dst, uint64(field<<3|wire))
}

func appendPBUvarint(dst []byte, value uint64) []byte {
	for value >= 0x80 {
		dst = append(dst, byte(value)|0x80)
		value >>= 7
	}
	return append(dst, byte(value))
}

func consumePBTag(data []byte) (field int, wire int, n int, err error) {
	v, n, err := consumePBVarint(data)
	if err != nil {
		return 0, 0, 0, err
	}
	return int(v >> 3), int(v & 0x7), n, nil
}

func consumePBVarint(data []byte) (uint64, int, error) {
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

func consumePBSVarint(data []byte) (int64, int, error) {
	v, n, err := consumePBVarint(data)
	if err != nil {
		return 0, 0, err
	}
	return decodeZigZag64(v), n, nil
}

func consumePBBool(data []byte) (bool, int, error) {
	v, n, err := consumePBVarint(data)
	if err != nil {
		return false, 0, err
	}
	return v != 0, n, nil
}

func consumePBString(data []byte) (string, int, error) {
	v, n, err := consumePBBytes(data)
	if err != nil {
		return "", 0, err
	}
	return string(v), n, nil
}

func consumePBBytes(data []byte) ([]byte, int, error) {
	n, m, err := consumePBVarint(data)
	if err != nil {
		return nil, 0, err
	}
	total := m + int(n)
	if total > len(data) {
		return nil, 0, fmt.Errorf("truncated protobuf bytes")
	}
	return data[m:total], total, nil
}

func consumePBFixed32(data []byte) (uint32, int, error) {
	if len(data) < 4 {
		return 0, 0, fmt.Errorf("truncated fixed32")
	}
	return binary.LittleEndian.Uint32(data[:4]), 4, nil
}

func consumePBFixed64(data []byte) (uint64, int, error) {
	if len(data) < 8 {
		return 0, 0, fmt.Errorf("truncated fixed64")
	}
	return binary.LittleEndian.Uint64(data[:8]), 8, nil
}

func skipPBField(data []byte, wire int) (int, error) {
	switch wire {
	case 0:
		_, n, err := consumePBVarint(data)
		return n, err
	case 1:
		if len(data) < 8 {
			return 0, fmt.Errorf("truncated fixed64")
		}
		return 8, nil
	case 2:
		_, n, err := consumePBBytes(data)
		return n, err
	case 5:
		if len(data) < 4 {
			return 0, fmt.Errorf("truncated fixed32")
		}
		return 4, nil
	default:
		return 0, fmt.Errorf("unsupported wire type %d", wire)
	}
}

func unmarshalPBStringMapEntry(data []byte) (string, string, error) {
	var key, value string
	for len(data) > 0 {
		field, wire, n, err := consumePBTag(data)
		if err != nil {
			return "", "", err
		}
		data = data[n:]
		switch field {
		case 1:
			key, n, err = consumePBString(data)
		case 2:
			value, n, err = consumePBString(data)
		default:
			n, err = skipPBField(data, wire)
		}
		if err != nil {
			return "", "", err
		}
		data = data[n:]
	}
	return key, value, nil
}

func encodeZigZag64(v int64) uint64 {
	return uint64(v<<1) ^ uint64(v>>63)
}

func decodeZigZag64(v uint64) int64 {
	return int64((v >> 1) ^ uint64((int64(v&1)<<63)>>63))
}
