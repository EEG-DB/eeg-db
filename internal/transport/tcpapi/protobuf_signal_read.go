package tcpapi

import (
	"context"
	"fmt"
	"math"
	"net"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	domain "github.com/EEG-DB/eegdb-storage"
	"github.com/EEG-DB/eeg-db/internal/application"
	protocolv1 "github.com/EEG-DB/eeg-db/internal/gen/eegdb/v1"
	"github.com/EEG-DB/eeg-db/pkg/audit"
)

const maxReadBatchSamples = 65536

func (s *protobufSession) handleProtobufReadBatch(ctx context.Context, conn net.Conn, request *protocolv1.ReadBatchRequest) (*protocolv1.Envelope, error) {
	channelID, endIndex, err := validateProtobufRead(request.GetStudyId(), request.GetChannelId(), request.GetStartIndex(), request.GetSampleCount())
	if err != nil {
		return nil, err
	}
	batch, endIndex, done, err := s.indexedPage(ctx, request.GetStudyId(), channelID, request.GetDataType(), request.GetStartIndex(), endIndex, request.GetIndexed(), request.EndIndexExclusive)
	if err != nil {
		return nil, protobufServiceError(err)
	}
	raw, count, dataType, err := encodeSampleBytes(batch.Values())
	if err != nil {
		return nil, protobufServiceError(err)
	}
	s.auditProtobufRead(conn, request.GetStudyId(), channelID, request.GetStartIndex(), endIndex, count, dataType, "read_batch")
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_ReadBatchResponse{
		ReadBatchResponse: &protocolv1.ReadBatchResponse{
			StudyId: request.GetStudyId(), ChannelId: uint32(channelID), DataType: dataType,
			StartIndex: request.GetStartIndex(), SampleCount: count, Spans: protoSpans(batch.Spans), NextIndex: endIndex, Done: done, SamplesLe: raw,
		},
	}}, nil
}

func (s *protobufSession) handleProtobufReadCompressedBatch(ctx context.Context, conn net.Conn, request *protocolv1.ReadCompressedBatchRequest) (*protocolv1.Envelope, error) {
	if request.GetPayloadVersion() != eegcodec.PayloadVersion {
		return nil, invalidProtobufRequest("unsupported codec payload version %d (expected %d)", request.GetPayloadVersion(), eegcodec.PayloadVersion)
	}
	channelID, endIndex, err := validateProtobufRead(request.GetStudyId(), request.GetChannelId(), request.GetStartIndex(), request.GetSampleCount())
	if err != nil {
		return nil, err
	}
	codec, err := blockCodecFromProto(request.GetBlockCodec())
	if err != nil {
		return nil, invalidProtobufRequest("%v", err)
	}
	batch, endIndex, done, err := s.indexedPage(ctx, request.GetStudyId(), channelID, request.GetDataType(), request.GetStartIndex(), endIndex, request.GetIndexed(), request.EndIndexExclusive)
	if err != nil {
		return nil, protobufServiceError(err)
	}
	var compressed []byte
	var algorithm uint8
	var count uint32
	if batch.Count() > 0 {
		compressed, algorithm, count, err = encodeCompressedSamples(batch.Values(), codec, s.channelSampleRate(ctx, request.GetStudyId(), channelID))
	}
	if err != nil {
		return nil, protobufServiceError(err)
	}
	s.auditProtobufRead(conn, request.GetStudyId(), channelID, request.GetStartIndex(), endIndex, count, request.GetDataType(), "read_compressed_batch")
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_ReadCompressedBatchResponse{
		ReadCompressedBatchResponse: &protocolv1.ReadCompressedBatchResponse{
			StudyId: request.GetStudyId(), ChannelId: uint32(channelID), DataType: request.GetDataType(),
			StartIndex: request.GetStartIndex(), SampleCount: count, Spans: protoSpans(batch.Spans), NextIndex: endIndex, Done: done, CompressionAlgorithm: uint32(algorithm), CompressedData: compressed, PayloadVersion: eegcodec.PayloadVersion,
		},
	}}, nil
}

func (s *protobufSession) handleProtobufQueryChannel(ctx context.Context, conn net.Conn, request *protocolv1.QueryChannelRequest) (*protocolv1.Envelope, error) {
	if request.GetStudyId() == "" {
		return nil, invalidProtobufRequest("study_id is required")
	}
	if request.GetChannelId() > math.MaxUint16 {
		return nil, invalidProtobufRequest("channel_id out of range: %d", request.GetChannelId())
	}
	channelID := uint16(request.GetChannelId())
	references, err := protobufReferenceIDs(request.GetReferenceChannelIds())
	if err != nil {
		return nil, err
	}
	useIndex := request.StartIndex != nil || request.EndIndex != nil
	useTime := request.StartTimeUs != nil || request.EndTimeUs != nil
	if useIndex && useTime {
		return nil, invalidProtobufRequest("index and time ranges cannot be combined")
	}
	startIndex, endIndex := request.GetStartIndex(), request.GetEndIndex()
	if useIndex && endIndex != 0 && endIndex < startIndex {
		return nil, invalidProtobufRequest("end_index must be >= start_index")
	}

	factor := request.GetDownsampleFactor()
	if request.DownsampleFactor != nil && (factor == 0 || factor > math.MaxInt32) {
		return nil, invalidProtobufRequest("downsample_factor out of range: %d", factor)
	}
	result, err := s.services.QuerySignal(ctx, application.SignalQuery{
		StudyID: request.GetStudyId(), ChannelID: channelID,
		UseIndex: useIndex, StartIndex: startIndex, EndIndex: endIndex,
		StartTimeUS: request.GetStartTimeUs(), EndTimeUS: request.GetEndTimeUs(),
		Physical: request.GetPhysical(), References: references,
		Downsample: int(factor), DownsampleMethod: request.GetDownsampleMethod(),
	})
	if err != nil {
		return nil, protobufServiceError(err)
	}
	raw, count, wireType, err := encodeSampleBytes(result.Samples.Values())
	if err != nil {
		return nil, protobufServiceError(err)
	}
	s.audit(audit.Event{Action: audit.ActionQueryChannel, StudyID: request.GetStudyId(), Detail: map[string]interface{}{
		"protocol": "tcp", "database_id": s.databaseID, "remote_addr": conn.RemoteAddr().String(), "channel_id": channelID,
		"sample_count": count, "data_type": result.DataType, "physical": request.GetPhysical(), "references": references,
	}})
	if len(result.Spans) > 0 {
		startIndex = result.Spans[0].Start
	}
	return queryChannelEnvelope(
		request, startIndex, raw, count, wireType, request.GetPhysical(), result.Unit,
		request.GetReferenceChannelIds(), uint32(result.DownsampleFactor), result.EffectiveSampleRate, protoSpans(result.Spans),
	), nil
}

func validateProtobufRead(studyID string, rawChannelID uint32, startIndex uint64, sampleCount uint32) (uint16, uint64, error) {
	if studyID == "" {
		return 0, 0, invalidProtobufRequest("study_id is required")
	}
	if rawChannelID > math.MaxUint16 {
		return 0, 0, invalidProtobufRequest("channel_id out of range: %d", rawChannelID)
	}
	if sampleCount == 0 || sampleCount > maxReadBatchSamples {
		return 0, 0, invalidProtobufRequest("sample_count out of range: %d", sampleCount)
	}
	endIndex := startIndex + uint64(sampleCount)
	if endIndex < startIndex {
		return 0, 0, invalidProtobufRequest("sample range overflows uint64")
	}
	return uint16(rawChannelID), endIndex, nil
}

func (s *protobufSession) indexedPage(ctx context.Context, studyID string, id uint16, dataType protocolv1.DataType, start, end uint64, indexed bool, limit *uint64) (domain.SampleBatch, uint64, bool, error) {
	var empty domain.SampleBatch
	if limit != nil {
		if *limit <= start {
			return empty, 0, false, domain.InvalidArgument("page starts beyond scan limit")
		}
		end = min(end, *limit)
	}
	study, err := s.services.GetStudyMetadata(ctx, studyID)
	if err != nil {
		return empty, 0, false, err
	}
	ch, ok := application.FindChannel(study, id)
	if !ok {
		return empty, 0, false, domain.NotFound("channel", fmt.Sprint(id))
	}
	if dataTypeToProto(ch.DataType) != dataType {
		return empty, 0, false, domain.InvalidArgument("channel data type mismatch")
	}
	batches, err := s.services.QueryChannelsByIndex(ctx, studyID, map[uint16]domain.IndexRange{id: {Start: start, End: end}})
	if err != nil {
		return empty, 0, false, err
	}
	b := batches[id]
	b.DataType = ch.DataType
	if !indexed && (len(b.Spans) > 1 || len(b.Spans) == 1 && b.Spans[0].Start != start) {
		return empty, 0, false, domain.InvalidArgument("sparse data requires indexed reads")
	}
	return b, end, limit != nil && end == *limit, nil
}

func encodeCompressedSamples(samples any, codec eegcodec.BlockCodec, sampleRate float64) ([]byte, uint8, uint32, error) {
	switch values := samples.(type) {
	case []int16:
		data, algorithm, err := eegcodec.EncodeInt16SamplesWithCodec(values, codec, sampleRate, wire.DefaultSegmentDurationSec)
		return data, uint8(algorithm), uint32(len(values)), err
	case []int32:
		data, algorithm, err := eegcodec.EncodeInt32SamplesWithCodec(values, codec, sampleRate, wire.DefaultSegmentDurationSec)
		return data, uint8(algorithm), uint32(len(values)), err
	case []float32:
		data, algorithm, err := eegcodec.EncodeFloat32SamplesWithCodec(values, codec)
		return data, uint8(algorithm), uint32(len(values)), err
	case []float64:
		data, algorithm, err := eegcodec.EncodeFloat64SamplesWithCodec(values, codec)
		return data, uint8(algorithm), uint32(len(values)), err
	case []int64:
		data, algorithm, err := eegcodec.EncodeInt64SamplesWithCodec(values, codec)
		return data, uint8(algorithm), uint32(len(values)), err
	default:
		return nil, 0, 0, fmt.Errorf("unsupported sample type %T", samples)
	}
}

func protobufReferenceIDs(raw []uint32) ([]uint16, error) {
	out := make([]uint16, 0, len(raw))
	for _, value := range raw {
		if value > math.MaxUint16 {
			return nil, invalidProtobufRequest("reference channel_id out of range: %d", value)
		}
		out = append(out, uint16(value))
	}
	return out, nil
}

func queryChannelEnvelope(request *protocolv1.QueryChannelRequest, startIndex uint64, raw []byte, count uint32, dataType protocolv1.DataType, physical bool, unit string, refs []uint32, factor uint32, rate float64, spans []*protocolv1.SampleSpan) *protocolv1.Envelope {
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_QueryChannelResponse{
		QueryChannelResponse: &protocolv1.QueryChannelResponse{
			StudyId: request.GetStudyId(), ChannelId: request.GetChannelId(), DataType: dataType,
			StartIndex: startIndex, SampleCount: count, SamplesLe: raw, Physical: physical, Unit: unit,
			Spans: spans, ReferenceChannelIds: refs, DownsampleFactor: factor, EffectiveSampleRate: rate,
		},
	}}
}

func (s *protobufSession) auditProtobufRead(conn net.Conn, studyID string, channelID uint16, startIndex, endIndex uint64, count uint32, dataType protocolv1.DataType, mode string) {
	s.audit(audit.Event{Action: audit.ActionQueryChannel, StudyID: studyID, Detail: map[string]interface{}{
		"protocol": "tcp", "database_id": s.databaseID, "remote_addr": conn.RemoteAddr().String(), "channel_id": channelID,
		"idx_start": startIndex, "idx_end": endIndex, "sample_count": count, "data_type": dataType.String(), "mode": mode,
	}})
}

func (s *protobufSession) channelSampleRate(ctx context.Context, studyID string, channelID uint16) float64 {
	study, err := s.services.GetStudyMetadata(ctx, studyID)
	if err != nil {
		return 0
	}
	for _, channel := range study.Channels {
		if channel.ChannelID == channelID {
			return channel.SampleRate
		}
	}
	return 0
}
