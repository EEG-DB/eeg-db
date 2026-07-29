package application

import (
	"context"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/query"
)

// SignalMetadataService resolves channel storage types.
type SignalMetadataService interface {
	GetChannelDataType(ctx context.Context, studyID string, channelID uint16) (uint8, error)
}

// Int16SignalReadService provides raw int16 channel queries.
type Int16SignalReadService interface {
	QueryChannel(ctx context.Context, studyID string, channelID uint16) ([]int16, error)
	QueryChannelByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int16, error)
	QueryChannelRange(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]int16, error)
}

// TypedSignalReadService provides non-int16 channel queries.
type TypedSignalReadService interface {
	QueryChannelInt24(ctx context.Context, studyID string, channelID uint16) ([]int32, error)
	QueryChannelInt24ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int32, error)
	QueryChannelInt24Range(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]int32, error)
	QueryChannelFloat32ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float32, error)
	QueryChannelFloat32Range(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]float32, error)
	QueryChannelFloat64ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float64, error)
	QueryChannelFloat64Range(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]float64, error)
	QueryChannelInt64ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int64, error)
	QueryChannelInt64Range(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]int64, error)
}

// SignalTransformService provides downsampled and rereferenced queries.
type SignalTransformService interface {
	QueryChannelDownsample(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64, factor int, method string) ([]int16, float64, error)
	QueryChannelRereferenceByIndex(ctx context.Context, studyID string, channelID uint16, referenceIDs []uint16, startIndex, endIndex uint64) ([]float64, string, error)
	QueryChannelRereferenceRange(ctx context.Context, studyID string, channelID uint16, referenceIDs []uint16, startTime, endTime int64) ([]float64, string, error)
}

// MultiChannelSignalReadService loads aligned channels for analysis queries.
type MultiChannelSignalReadService interface {
	QueryChannelsByIndex(ctx context.Context, studyID string, channelIDs []uint16, startIndex, endIndex uint64, physical bool, referenceIDs []uint16) ([]query.ChannelResult, error)
}

// SignalReadService is the complete database-facing signal read capability
// used to compose higher-level application query services.
type SignalReadService interface {
	SignalMetadataService
	Int16SignalReadService
	TypedSignalReadService
	SignalTransformService
	MultiChannelSignalReadService
}

// TCPSignalReadService excludes HTTP-only multi-channel analysis queries.
type TCPSignalReadService interface {
	SignalMetadataService
	Int16SignalReadService
	TypedSignalReadService
	SignalTransformService
}

// SignalWriteService accepts HTTP streaming and batch signal writes.
type SignalWriteService interface {
	WriteSample(ctx context.Context, studyID string, channelID uint16, sampleIndex uint64, value int16) error
	WriteSampleBatch(ctx context.Context, studyID string, channelID uint16, sampleIndices []uint64, values []int16) (int, error)
	WriteContinuousBatch(ctx context.Context, studyID string, channelID uint16, startIndex uint64, batch domain.SampleBatch) (int, error)
	FlushMemTable(ctx context.Context, studyID string) error
}

// TCPSignalWriteService is the write subset used by the TCP protocol.
type TCPSignalWriteService interface {
	WriteSample(ctx context.Context, studyID string, channelID uint16, sampleIndex uint64, value int16) error
	WriteContinuousBatch(ctx context.Context, studyID string, channelID uint16, startIndex uint64, batch domain.SampleBatch) (int, error)
	FlushMemTable(ctx context.Context, studyID string) error
}
