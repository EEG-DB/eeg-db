package httpapi

import (
	"encoding/binary"
	"math"
	"reflect"
	"strings"
	"testing"

	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	protocolv1 "github.com/EEG-DB/eeg-db/proto/gen/go/eegdb/v1"
)

func TestDecodeHTTPProtobufSamples(t *testing.T) {
	int16Bytes := make([]byte, 4)
	binary.LittleEndian.PutUint16(int16Bytes[0:], uint16(1))
	binary.LittleEndian.PutUint16(int16Bytes[2:], uint16(65534))

	int24Bytes := make([]byte, 8)
	binary.LittleEndian.PutUint32(int24Bytes[0:], uint32(8388607))
	int24Negative := int32(-8388608)
	binary.LittleEndian.PutUint32(int24Bytes[4:], uint32(int24Negative))

	float32Bytes := make([]byte, 8)
	binary.LittleEndian.PutUint32(float32Bytes[0:], math.Float32bits(1.5))
	binary.LittleEndian.PutUint32(float32Bytes[4:], math.Float32bits(-2.25))

	float64Bytes := make([]byte, 16)
	binary.LittleEndian.PutUint64(float64Bytes[0:], math.Float64bits(1.5))
	binary.LittleEndian.PutUint64(float64Bytes[8:], math.Float64bits(-2.25))

	int64Bytes := make([]byte, 16)
	binary.LittleEndian.PutUint64(int64Bytes[0:], uint64(1))
	int64Negative := int64(-2)
	binary.LittleEndian.PutUint64(int64Bytes[8:], uint64(int64Negative))

	tests := []struct {
		name     string
		dataType protocolv1.DataType
		raw      []byte
		wantType uint8
		want     any
	}{
		{"int16", protocolv1.DataType_DATA_TYPE_INT16, int16Bytes, domain.DataTypeADC_RAW_INT16, []int16{1, -2}},
		{"int24", protocolv1.DataType_DATA_TYPE_INT24, int24Bytes, domain.DataTypeADC_RAW_INT24, []int32{8388607, -8388608}},
		{"float32", protocolv1.DataType_DATA_TYPE_FLOAT32, float32Bytes, domain.DataTypeFLOAT32, []float32{1.5, -2.25}},
		{"float64", protocolv1.DataType_DATA_TYPE_FLOAT64, float64Bytes, domain.DataTypeFLOAT64, []float64{1.5, -2.25}},
		{"int64", protocolv1.DataType_DATA_TYPE_INT64, int64Bytes, domain.DataTypeINT64, []int64{1, -2}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			gotType, got, err := decodeHTTPProtobufSamples(&protocolv1.WriteBatchRequest{
				DataType:    test.dataType,
				SampleCount: 2,
				SamplesLe:   test.raw,
			})
			if err != nil {
				t.Fatalf("decodeHTTPProtobufSamples() error = %v", err)
			}
			if gotType != test.wantType {
				t.Fatalf("data type = %d, want %d", gotType, test.wantType)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("samples = %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestDecodeHTTPProtobufSamplesRejectsInvalidPayloads(t *testing.T) {
	tests := []struct {
		name    string
		request *protocolv1.WriteBatchRequest
		want    string
	}{
		{"empty", &protocolv1.WriteBatchRequest{}, "sample_count must be positive"},
		{"unsupported", &protocolv1.WriteBatchRequest{SampleCount: 1}, "unsupported data type"},
		{
			"size mismatch",
			&protocolv1.WriteBatchRequest{
				DataType: protocolv1.DataType_DATA_TYPE_INT16, SampleCount: 2, SamplesLe: []byte{1, 0},
			},
			"samples_le size mismatch",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, _, err := decodeHTTPProtobufSamples(test.request)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
		})
	}
}
