package httpapi

import (
	"bytes"
	"context"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/domain"
)

func exportChannelArrow(ctx context.Context, database application.SignalReadService, study *domain.StudyMetadata, channelID uint16, startIndex, endIndex uint64) ([]byte, error) {
	dataType, err := database.GetChannelDataType(ctx, study.StudyID, channelID)
	if err != nil {
		return nil, err
	}

	mem := memory.NewGoAllocator()
	var schema *arrow.Schema
	var record arrow.Record

	switch dataType {
	case domain.DataTypeFLOAT32:
		samples, err := database.QueryChannelFloat32ByIndex(ctx, study.StudyID, channelID, startIndex, endIndex)
		if err != nil {
			return nil, err
		}
		schema = arrow.NewSchema([]arrow.Field{
			{Name: "sample_index", Type: arrow.PrimitiveTypes.Uint64, Nullable: false},
			{Name: "value", Type: arrow.PrimitiveTypes.Float32, Nullable: false},
		}, nil)
		idxB := array.NewUint64Builder(mem)
		valB := array.NewFloat32Builder(mem)
		defer idxB.Release()
		defer valB.Release()
		for i, v := range samples {
			idxB.Append(startIndex + uint64(i))
			valB.Append(v)
		}
		record = array.NewRecord(schema, []arrow.Array{idxB.NewArray(), valB.NewArray()}, int64(len(samples)))
	default:
		samples, err := database.QueryChannelByIndex(ctx, study.StudyID, channelID, startIndex, endIndex)
		if err != nil {
			return nil, err
		}
		schema = arrow.NewSchema([]arrow.Field{
			{Name: "sample_index", Type: arrow.PrimitiveTypes.Uint64, Nullable: false},
			{Name: "value", Type: arrow.PrimitiveTypes.Int16, Nullable: false},
		}, nil)
		idxB := array.NewUint64Builder(mem)
		valB := array.NewInt16Builder(mem)
		defer idxB.Release()
		defer valB.Release()
		for i, v := range samples {
			idxB.Append(startIndex + uint64(i))
			valB.Append(v)
		}
		record = array.NewRecord(schema, []arrow.Array{idxB.NewArray(), valB.NewArray()}, int64(len(samples)))
	}
	defer record.Release()

	var buf bytes.Buffer
	w := ipc.NewWriter(&buf, ipc.WithSchema(schema))
	if err := w.Write(record); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
