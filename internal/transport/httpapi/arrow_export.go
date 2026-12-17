package httpapi

import (
	"bytes"
	"fmt"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/EEG-DB/eeg-db/internal/application"
)

func encodeChannelArrow(result application.ChannelExportResult) ([]byte, error) {
	mem := memory.NewGoAllocator()
	indexBuilder := array.NewUint64Builder(mem)
	defer indexBuilder.Release()
	for i := 0; i < result.Count; i++ {
		indexBuilder.Append(result.StartIndex + uint64(i))
	}
	indexes := indexBuilder.NewArray()
	defer indexes.Release()

	var (
		valueType arrow.DataType
		values    arrow.Array
	)
	switch result.DataType {
	case "int16":
		builder := array.NewInt16Builder(mem)
		defer builder.Release()
		builder.AppendValues(result.Samples.Int16, nil)
		valueType, values = arrow.PrimitiveTypes.Int16, builder.NewArray()
	case "int24":
		builder := array.NewInt32Builder(mem)
		defer builder.Release()
		builder.AppendValues(result.Samples.Int24, nil)
		valueType, values = arrow.PrimitiveTypes.Int32, builder.NewArray()
	case "float32":
		builder := array.NewFloat32Builder(mem)
		defer builder.Release()
		builder.AppendValues(result.Samples.Float32, nil)
		valueType, values = arrow.PrimitiveTypes.Float32, builder.NewArray()
	case "float64":
		builder := array.NewFloat64Builder(mem)
		defer builder.Release()
		builder.AppendValues(result.Samples.Float64, nil)
		valueType, values = arrow.PrimitiveTypes.Float64, builder.NewArray()
	case "int64":
		builder := array.NewInt64Builder(mem)
		defer builder.Release()
		builder.AppendValues(result.Samples.Int64, nil)
		valueType, values = arrow.PrimitiveTypes.Int64, builder.NewArray()
	default:
		return nil, fmt.Errorf("unsupported Arrow export data type %q", result.DataType)
	}
	defer values.Release()
	if values.Len() != result.Count {
		return nil, fmt.Errorf("Arrow export sample count mismatch: got %d values, want %d", values.Len(), result.Count)
	}

	schema := arrow.NewSchema([]arrow.Field{
		{Name: "sample_index", Type: arrow.PrimitiveTypes.Uint64, Nullable: false},
		{Name: "value", Type: valueType, Nullable: false},
	}, nil)
	record := array.NewRecord(schema, []arrow.Array{indexes, values}, int64(result.Count))
	defer record.Release()

	var buf bytes.Buffer
	writer := ipc.NewWriter(&buf, ipc.WithSchema(schema))
	if err := writer.Write(record); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
