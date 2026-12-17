package httpapi

import (
	"bytes"
	"encoding/json"
	"testing"

	protocolv1 "github.com/EEG-DB/eeg-db/internal/gen/eegdb/v1"
	"google.golang.org/protobuf/proto"
)

func BenchmarkJSONWriteSample(b *testing.B) {
	request := map[string]interface{}{"sample_index": uint64(1000), "value": int16(1234)}
	for i := 0; i < b.N; i++ {
		var buffer bytes.Buffer
		_ = json.NewEncoder(&buffer).Encode(request)
	}
}

func BenchmarkProtobufWriteSample(b *testing.B) {
	request := &protocolv1.WriteSampleRequest{SampleIndex: 1000, Value: 1234}
	for i := 0; i < b.N; i++ {
		_, _ = proto.Marshal(request)
	}
}

func BenchmarkJSONWriteBatch100(b *testing.B) {
	request := map[string]interface{}{"start_index": uint64(1000), "values": make([]int16, 100)}
	for i := 0; i < b.N; i++ {
		var buffer bytes.Buffer
		_ = json.NewEncoder(&buffer).Encode(request)
	}
}

func BenchmarkProtobufWriteBatchInt16_100(b *testing.B) {
	benchmarkProtobufWriteBatch(b, protocolv1.DataType_DATA_TYPE_INT16, 100, 2)
}

func BenchmarkProtobufWriteBatchFloat32_100(b *testing.B) {
	benchmarkProtobufWriteBatch(b, protocolv1.DataType_DATA_TYPE_FLOAT32, 100, 4)
}

func BenchmarkJSONWriteBatch1000(b *testing.B) {
	request := map[string]interface{}{"start_index": uint64(1000), "values": make([]int16, 1000)}
	for i := 0; i < b.N; i++ {
		var buffer bytes.Buffer
		_ = json.NewEncoder(&buffer).Encode(request)
	}
}

func BenchmarkProtobufWriteBatchInt16_1000(b *testing.B) {
	benchmarkProtobufWriteBatch(b, protocolv1.DataType_DATA_TYPE_INT16, 1000, 2)
}

func BenchmarkProtobufWriteBatchFloat64_1000(b *testing.B) {
	benchmarkProtobufWriteBatch(b, protocolv1.DataType_DATA_TYPE_FLOAT64, 1000, 8)
}

func benchmarkProtobufWriteBatch(b *testing.B, dataType protocolv1.DataType, count, width int) {
	request := &protocolv1.WriteBatchRequest{
		StartIndex: 1000, DataType: dataType, SampleCount: uint32(count), SamplesLe: make([]byte, count*width),
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = proto.Marshal(request)
	}
}
