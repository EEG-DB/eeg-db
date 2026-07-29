package tcpapi

import (
	"context"
	"fmt"
	"math"
	"net"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	protocolv1 "github.com/eegdb/eegdb/internal/gen/eegdb/v1"
	"github.com/eegdb/eegdb/pkg/domain"
)

const maxReadBatchSamples = 65536

func (s *protobufSession) handleProtobufReadBatch(ctx context.Context, conn net.Conn, request *protocolv1.ReadBatchRequest) (*protocolv1.Envelope, error) {
	channelID, endIndex, err := validateProtobufRead(request.GetStudyId(), request.GetChannelId(), request.GetStartIndex(), request.GetSampleCount())
	if err != nil {
		return nil, err
	}
	samples, err := s.queryTypedByIndex(ctx, request.GetStudyId(), channelID, request.GetDataType(), request.GetStartIndex(), endIndex)
	if err != nil {
		return nil, protobufServiceError(err)
	}
	raw, count, dataType, err := encodeSampleBytes(samples)
	if err != nil {
		return nil, protobufServiceError(err)
	}
	s.auditProtobufRead(conn, request.GetStudyId(), channelID, request.GetStartIndex(), endIndex, count, dataType, "read_batch")
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_ReadBatchResponse{
		ReadBatchResponse: &protocolv1.ReadBatchResponse{
			StudyId: request.GetStudyId(), ChannelId: uint32(channelID), DataType: dataType,
			StartIndex: request.GetStartIndex(), SampleCount: count, SamplesLe: raw,
		},
	}}, nil
}

func (s *protobufSession) handleProtobufReadCompressedBatch(ctx context.Context, conn net.Conn, request *protocolv1.ReadCompressedBatchRequest) (*protocolv1.Envelope, error) {
	channelID, endIndex, err := validateProtobufRead(request.GetStudyId(), request.GetChannelId(), request.GetStartIndex(), request.GetSampleCount())
	if err != nil {
		return nil, err
	}
	codec, err := blockCodecFromProto(request.GetBlockCodec())
	if err != nil {
		return nil, invalidProtobufRequest("%v", err)
	}
	samples, err := s.queryTypedByIndex(ctx, request.GetStudyId(), channelID, request.GetDataType(), request.GetStartIndex(), endIndex)
	if err != nil {
		return nil, protobufServiceError(err)
	}
	compressed, algorithm, count, err := encodeCompressedSamples(samples, codec, s.channelSampleRate(ctx, request.GetStudyId(), channelID))
	if err != nil {
		return nil, protobufServiceError(err)
	}
	s.auditProtobufRead(conn, request.GetStudyId(), channelID, request.GetStartIndex(), endIndex, count, request.GetDataType(), "read_compressed_batch")
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_ReadCompressedBatchResponse{
		ReadCompressedBatchResponse: &protocolv1.ReadCompressedBatchResponse{
			StudyId: request.GetStudyId(), ChannelId: uint32(channelID), DataType: request.GetDataType(),
			StartIndex: request.GetStartIndex(), SampleCount: count, CompressionAlgorithm: uint32(algorithm), CompressedData: compressed,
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

	if request.DownsampleFactor != nil {
		if len(references) > 0 {
			return nil, invalidProtobufRequest("reference channels cannot be combined with downsample")
		}
		factor := request.GetDownsampleFactor()
		if factor == 0 || factor > math.MaxInt32 {
			return nil, invalidProtobufRequest("downsample_factor out of range: %d", factor)
		}
		if !useIndex {
			study, getErr := s.services.GetStudyMetadata(ctx, request.GetStudyId())
			if getErr != nil {
				return nil, protobufServiceError(getErr)
			}
			startIndex, endIndex = study.StartIndex, study.EndIndex
			if endIndex == 0 {
				endIndex = math.MaxUint64
			}
		}
		method := request.GetDownsampleMethod()
		if method == "" {
			method = "mean"
		}
		samples, effectiveRate, queryErr := s.services.QueryChannelDownsample(ctx, request.GetStudyId(), channelID, startIndex, endIndex, int(factor), method)
		if queryErr != nil {
			return nil, protobufServiceError(queryErr)
		}
		raw, count, dataType, encodeErr := encodeSampleBytes(samples)
		if encodeErr != nil {
			return nil, protobufServiceError(encodeErr)
		}
		return queryChannelEnvelope(request, startIndex, raw, count, dataType, false, "", nil, factor, effectiveRate), nil
	}

	dataType, err := s.services.GetChannelDataType(ctx, request.GetStudyId(), channelID)
	if err != nil {
		return nil, protobufServiceError(err)
	}
	samples, physical, unit, err := s.queryProtobufChannel(ctx, request, channelID, references, dataType, useIndex, useTime)
	if err != nil {
		return nil, err
	}
	raw, count, wireType, err := encodeSampleBytes(samples)
	if err != nil {
		return nil, protobufServiceError(err)
	}
	s.services.Audit("query_channel", request.GetStudyId(), map[string]interface{}{
		"protocol": "tcp", "database_id": s.databaseID, "remote_addr": conn.RemoteAddr().String(), "channel_id": channelID,
		"sample_count": count, "data_type": dataType, "physical": physical, "references": references,
	})
	return queryChannelEnvelope(request, startIndex, raw, count, wireType, physical, unit, request.GetReferenceChannelIds(), 0, 0), nil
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

func (s *protobufSession) queryTypedByIndex(ctx context.Context, studyID string, channelID uint16, dataType protocolv1.DataType, startIndex, endIndex uint64) (any, error) {
	switch dataType {
	case protocolv1.DataType_DATA_TYPE_INT16:
		return s.services.QueryChannelByIndex(ctx, studyID, channelID, startIndex, endIndex)
	case protocolv1.DataType_DATA_TYPE_INT24:
		return s.services.QueryChannelInt24ByIndex(ctx, studyID, channelID, startIndex, endIndex)
	case protocolv1.DataType_DATA_TYPE_FLOAT32:
		return s.services.QueryChannelFloat32ByIndex(ctx, studyID, channelID, startIndex, endIndex)
	case protocolv1.DataType_DATA_TYPE_FLOAT64:
		return s.services.QueryChannelFloat64ByIndex(ctx, studyID, channelID, startIndex, endIndex)
	case protocolv1.DataType_DATA_TYPE_INT64:
		return s.services.QueryChannelInt64ByIndex(ctx, studyID, channelID, startIndex, endIndex)
	default:
		return nil, fmt.Errorf("unsupported data type %s", dataType)
	}
}

func encodeCompressedSamples(samples any, codec eegcodec.BlockCodec, sampleRate float64) ([]byte, uint8, uint32, error) {
	switch values := samples.(type) {
	case []int16:
		data, algorithm, err := eegcodec.EncodeInt16SamplesWithCodec(values, codec, sampleRate)
		return data, algorithm, uint32(len(values)), err
	case []int32:
		data, algorithm, err := eegcodec.EncodeInt32SamplesWithCodec(values, codec, sampleRate)
		return data, algorithm, uint32(len(values)), err
	case []float32:
		data, algorithm, err := eegcodec.EncodeFloat32SamplesWithCodec(values, codec)
		return data, algorithm, uint32(len(values)), err
	case []float64:
		data, algorithm, err := eegcodec.EncodeFloat64SamplesWithCodec(values, codec)
		return data, algorithm, uint32(len(values)), err
	case []int64:
		data, algorithm, err := eegcodec.EncodeInt64SamplesWithCodec(values, codec)
		return data, algorithm, uint32(len(values)), err
	default:
		return nil, 0, 0, fmt.Errorf("unsupported sample type %T", samples)
	}
}

func (s *protobufSession) queryProtobufChannel(ctx context.Context, request *protocolv1.QueryChannelRequest, channelID uint16, refs []uint16, dataType uint8, useIndex, useTime bool) (any, bool, string, error) {
	startIndex, endIndex := request.GetStartIndex(), request.GetEndIndex()
	startTime, endTime := request.GetStartTimeUs(), request.GetEndTimeUs()
	if len(refs) > 0 {
		if dataType != domain.DataTypeADC_RAW_INT16 {
			return nil, false, "", invalidProtobufRequest("reference channels require an int16 source channel")
		}
		var samples []float64
		var unit string
		var err error
		if useIndex {
			samples, unit, err = s.services.QueryChannelRereferenceByIndex(ctx, request.GetStudyId(), channelID, refs, startIndex, endIndex)
		} else if useTime {
			samples, unit, err = s.services.QueryChannelRereferenceRange(ctx, request.GetStudyId(), channelID, refs, startTime, endTime)
		} else {
			study, getErr := s.services.GetStudyMetadata(ctx, request.GetStudyId())
			if getErr != nil {
				return nil, false, "", protobufServiceError(getErr)
			}
			end := study.EndIndex
			if end == 0 {
				end = math.MaxUint64
			}
			samples, unit, err = s.services.QueryChannelRereferenceByIndex(ctx, request.GetStudyId(), channelID, refs, study.StartIndex, end)
		}
		return samples, true, unit, protobufServiceError(err)
	}

	wireType := dataTypeToProto(dataType)
	var samples any
	var err error
	if useIndex {
		samples, err = s.queryTypedByIndex(ctx, request.GetStudyId(), channelID, wireType, startIndex, endIndex)
	} else if useTime {
		samples, err = s.queryTypedByTime(ctx, request.GetStudyId(), channelID, wireType, startTime, endTime)
	} else {
		samples, err = s.queryTypedAll(ctx, request.GetStudyId(), channelID, wireType)
	}
	if err != nil {
		return nil, false, "", protobufServiceError(err)
	}
	if request.GetPhysical() {
		int16Samples, ok := samples.([]int16)
		if !ok {
			return nil, false, "", invalidProtobufRequest("physical conversion is only supported for int16 channels")
		}
		study, getErr := s.services.GetStudyMetadata(ctx, request.GetStudyId())
		if getErr != nil {
			return nil, false, "", protobufServiceError(getErr)
		}
		physical, unit := physicalSamples(study, channelID, int16Samples)
		return physical, true, unit, nil
	}
	return samples, false, "", nil
}

func (s *protobufSession) queryTypedByTime(ctx context.Context, studyID string, channelID uint16, dataType protocolv1.DataType, startTime, endTime int64) (any, error) {
	switch dataType {
	case protocolv1.DataType_DATA_TYPE_INT16:
		return s.services.QueryChannelRange(ctx, studyID, channelID, startTime, endTime)
	case protocolv1.DataType_DATA_TYPE_INT24:
		return s.services.QueryChannelInt24Range(ctx, studyID, channelID, startTime, endTime)
	case protocolv1.DataType_DATA_TYPE_FLOAT32:
		return s.services.QueryChannelFloat32Range(ctx, studyID, channelID, startTime, endTime)
	case protocolv1.DataType_DATA_TYPE_FLOAT64:
		return s.services.QueryChannelFloat64Range(ctx, studyID, channelID, startTime, endTime)
	case protocolv1.DataType_DATA_TYPE_INT64:
		return s.services.QueryChannelInt64Range(ctx, studyID, channelID, startTime, endTime)
	default:
		return nil, fmt.Errorf("unsupported data type %s", dataType)
	}
}

func (s *protobufSession) queryTypedAll(ctx context.Context, studyID string, channelID uint16, dataType protocolv1.DataType) (any, error) {
	switch dataType {
	case protocolv1.DataType_DATA_TYPE_INT16:
		return s.services.QueryChannel(ctx, studyID, channelID)
	case protocolv1.DataType_DATA_TYPE_INT24:
		return s.services.QueryChannelInt24(ctx, studyID, channelID)
	default:
		study, err := s.services.GetStudyMetadata(ctx, studyID)
		if err != nil {
			return nil, err
		}
		end := study.EndIndex
		if end == 0 {
			end = math.MaxUint64
		}
		return s.queryTypedByIndex(ctx, studyID, channelID, dataType, study.StartIndex, end)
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

func queryChannelEnvelope(request *protocolv1.QueryChannelRequest, startIndex uint64, raw []byte, count uint32, dataType protocolv1.DataType, physical bool, unit string, refs []uint32, factor uint32, rate float64) *protocolv1.Envelope {
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_QueryChannelResponse{
		QueryChannelResponse: &protocolv1.QueryChannelResponse{
			StudyId: request.GetStudyId(), ChannelId: request.GetChannelId(), DataType: dataType,
			StartIndex: startIndex, SampleCount: count, SamplesLe: raw, Physical: physical, Unit: unit,
			ReferenceChannelIds: refs, DownsampleFactor: factor, EffectiveSampleRate: rate,
		},
	}}
}

func physicalSamples(study *domain.StudyMetadata, channelID uint16, samples []int16) ([]float64, string) {
	physicalMin, physicalMax, unit := -500.0, 500.0, "uV"
	for _, channel := range study.Channels {
		if channel.ChannelID == channelID {
			physicalMin, physicalMax = channel.PhysicalMin, channel.PhysicalMax
			if channel.Unit != "" {
				unit = channel.Unit
			}
			break
		}
	}
	return domain.Int16SamplesToPhysical(samples, physicalMin, physicalMax), unit
}

func (s *protobufSession) auditProtobufRead(conn net.Conn, studyID string, channelID uint16, startIndex, endIndex uint64, count uint32, dataType protocolv1.DataType, mode string) {
	s.services.Audit("query_channel", studyID, map[string]interface{}{
		"protocol": "tcp", "database_id": s.databaseID, "remote_addr": conn.RemoteAddr().String(), "channel_id": channelID,
		"idx_start": startIndex, "idx_end": endIndex, "sample_count": count, "data_type": dataType.String(), "mode": mode,
	})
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
