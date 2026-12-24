package httpapi

import (
	"bytes"
	storageapi "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"testing"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/EEG-DB/eeg-db/internal/application"
)

func TestEncodeChannelArrowSupportsAllSignalTypes(t *testing.T) {
	tests := []struct {
		name     string
		dataType string
		samples  storageapi.SampleValues
		arrow    arrow.DataType
	}{
		{name: "int16", dataType: "int16", samples: storageapi.Int16Values([]int16{-1, 2}), arrow: arrow.PrimitiveTypes.Int16},
		{name: "int24", dataType: "int24", samples: storageapi.Int24Values([]int32{-8_388_608, 8_388_607}), arrow: arrow.PrimitiveTypes.Int32},
		{name: "float32", dataType: "float32", samples: storageapi.Float32Values([]float32{1.25, 2.5}), arrow: arrow.PrimitiveTypes.Float32},
		{name: "float64", dataType: "float64", samples: storageapi.Float64Values([]float64{1.25, 2.5}), arrow: arrow.PrimitiveTypes.Float64},
		{name: "int64", dataType: "int64", samples: storageapi.Int64Values([]int64{-1 << 40, 1 << 40}), arrow: arrow.PrimitiveTypes.Int64},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := encodeChannelArrow(application.ChannelExportResult{
				StartIndex: 7, DataType: tt.dataType, Samples: tt.samples, Count: 2,
			})
			if err != nil {
				t.Fatalf("encodeChannelArrow: %v", err)
			}
			reader, err := ipc.NewReader(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("NewReader: %v", err)
			}
			defer reader.Release()
			if !reader.Next() {
				t.Fatalf("missing record: %v", reader.Err())
			}
			record := reader.Record()
			if got := record.Schema().Field(1).Type; !arrow.TypeEqual(got, tt.arrow) {
				t.Fatalf("value type = %v, want %v", got, tt.arrow)
			}
			if record.NumRows() != 2 {
				t.Fatalf("rows = %d, want 2", record.NumRows())
			}
			indexes := record.Column(0).(*array.Uint64)
			if indexes.Value(0) != 7 || indexes.Value(1) != 8 {
				t.Fatalf("indexes = [%d %d], want [7 8]", indexes.Value(0), indexes.Value(1))
			}
		})
	}
}
