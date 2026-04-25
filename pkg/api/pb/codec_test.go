package pb

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMarshalUnmarshalWriteSampleRequest(t *testing.T) {
	req := &WriteSampleRequest{
		Timestamp: 1714012800000000,
		Value:     1234,
	}

	data := MarshalWriteSampleRequest(req)
	require.Len(t, data, 12)

	decoded, err := UnmarshalWriteSampleRequest(data)
	require.NoError(t, err)
	assert.Equal(t, req.Timestamp, decoded.Timestamp)
	assert.Equal(t, req.Value, decoded.Value)
}

func TestMarshalUnmarshalWriteSampleResponse(t *testing.T) {
	resp := &WriteSampleResponse{Status: "ok"}

	data := MarshalWriteSampleResponse(resp)
	decoded, err := UnmarshalWriteSampleResponse(data)
	require.NoError(t, err)
	assert.Equal(t, resp.Status, decoded.Status)
}

func TestMarshalUnmarshalWriteBatchRequestInt16(t *testing.T) {
	req := &WriteBatchRequest{
		StartTimestamp: 1714012800000000,
		DataType:       DataTypeADC_RAW_INT16,
		Int16Data:      []int16{10, 20, 30, 40, 50},
	}

	data := MarshalWriteBatchRequest(req)
	decoded, err := UnmarshalWriteBatchRequest(data)
	require.NoError(t, err)
	assert.Equal(t, req.StartTimestamp, decoded.StartTimestamp)
	assert.Equal(t, req.DataType, decoded.DataType)
	assert.Equal(t, req.Int16Data, decoded.Int16Data)
	assert.Nil(t, decoded.FloatData)
	assert.Nil(t, decoded.DoubleData)
}

func TestMarshalUnmarshalWriteBatchRequestFloat32(t *testing.T) {
	req := &WriteBatchRequest{
		StartTimestamp: 1714012800000000,
		DataType:       DataTypeFLOAT32,
		FloatData:      []float32{1.5, 2.5, 3.5},
	}

	data := MarshalWriteBatchRequest(req)
	decoded, err := UnmarshalWriteBatchRequest(data)
	require.NoError(t, err)
	assert.Equal(t, req.StartTimestamp, decoded.StartTimestamp)
	assert.Equal(t, req.DataType, decoded.DataType)
	assert.Equal(t, req.FloatData, decoded.FloatData)
}

func TestMarshalUnmarshalWriteBatchRequestFloat64(t *testing.T) {
	req := &WriteBatchRequest{
		StartTimestamp: 1714012800000000,
		DataType:       DataTypeFLOAT64,
		DoubleData:     []float64{1.1, 2.2, 3.3},
	}

	data := MarshalWriteBatchRequest(req)
	decoded, err := UnmarshalWriteBatchRequest(data)
	require.NoError(t, err)
	assert.Equal(t, req.DoubleData, decoded.DoubleData)
}

func TestMarshalUnmarshalWriteBatchRequestInt24(t *testing.T) {
	req := &WriteBatchRequest{
		StartTimestamp: 1714012800000000,
		DataType:       DataTypeADC_RAW_INT24,
		Int24Data:      []int32{100000, 200000, 300000},
	}

	data := MarshalWriteBatchRequest(req)
	decoded, err := UnmarshalWriteBatchRequest(data)
	require.NoError(t, err)
	assert.Equal(t, req.Int24Data, decoded.Int24Data)
}

func TestMarshalUnmarshalWriteBatchRequestInt64(t *testing.T) {
	req := &WriteBatchRequest{
		StartTimestamp: 1714012800000000,
		DataType:       DataTypeINT64,
		Int64Data:      []int64{1000000000, 2000000000},
	}

	data := MarshalWriteBatchRequest(req)
	decoded, err := UnmarshalWriteBatchRequest(data)
	require.NoError(t, err)
	assert.Equal(t, req.Int64Data, decoded.Int64Data)
}

func TestMarshalUnmarshalWriteBatchResponse(t *testing.T) {
	resp := &WriteBatchResponse{Status: "ok", Written: 100}

	data := MarshalWriteBatchResponse(resp)
	decoded, err := UnmarshalWriteBatchResponse(data)
	require.NoError(t, err)
	assert.Equal(t, resp.Status, decoded.Status)
	assert.Equal(t, resp.Written, decoded.Written)
}

func TestUnmarshalWriteSampleRequestTooShort(t *testing.T) {
	_, err := UnmarshalWriteSampleRequest([]byte{1, 2, 3})
	assert.Error(t, err)
}

func TestUnmarshalWriteBatchRequestTooShort(t *testing.T) {
	_, err := UnmarshalWriteBatchRequest([]byte{1, 2})
	assert.Error(t, err)
}

func TestEmptyBatch(t *testing.T) {
	req := &WriteBatchRequest{
		StartTimestamp: 1000,
		DataType:       DataTypeADC_RAW_INT16,
	}
	data := MarshalWriteBatchRequest(req)
	decoded, err := UnmarshalWriteBatchRequest(data)
	require.NoError(t, err)
	assert.Len(t, decoded.Int16Data, 0)
	assert.Equal(t, int64(1000), decoded.StartTimestamp)
}

func TestSampleCount(t *testing.T) {
	req := &WriteBatchRequest{
		DataType:  DataTypeADC_RAW_INT16,
		Int16Data: []int16{1, 2, 3},
		FloatData: []float32{1.0, 2.0},
	}
	// Note: SampleCount sums all arrays, but normally only one should be set
	assert.Equal(t, 5, req.SampleCount())
}
