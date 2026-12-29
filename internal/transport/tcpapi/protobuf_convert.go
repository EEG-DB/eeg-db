package tcpapi

import (
	"encoding/binary"
	"fmt"
	"math"
	"time"

	protocolv1 "github.com/EEG-DB/eeg-db/proto/gen/go/eegdb/v1"
	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
)

func channelToProto(channel domain.ChannelDef) *protocolv1.ChannelDefinition {
	return &protocolv1.ChannelDefinition{
		CoilType: int32(channel.CoilType), Bad: channel.Bad, Location: locationToProto(channel.Location), SamplesPerRecord: uint32(channel.SamplesPerRecord), ChannelId: uint32(channel.ChannelID),
		Label:       channel.Label,
		Type:        channel.Type,
		Unit:        channel.Unit,
		SampleRate:  channel.SampleRate,
		DataType:    dataTypeToProto(channel.DataType),
		PhysicalMin: channel.PhysicalMin,
		PhysicalMax: channel.PhysicalMax,
		DigitalMin:  int64(channel.DigitalMin),
		DigitalMax:  int64(channel.DigitalMax),
		Prefilter:   channel.Prefilter,
		Transducer:  channel.Transducer,
	}
}

func channelFromProto(channel *protocolv1.ChannelDefinition) (domain.ChannelDef, error) {
	if channel == nil {
		return domain.ChannelDef{}, fmt.Errorf("channel is required")
	}
	if channel.GetChannelId() > math.MaxUint16 {
		return domain.ChannelDef{}, fmt.Errorf("channel_id out of range: %d", channel.GetChannelId())
	}
	if channel.GetDigitalMin() < math.MinInt32 || channel.GetDigitalMin() > math.MaxInt32 {
		return domain.ChannelDef{}, fmt.Errorf("digital_min out of range: %d", channel.GetDigitalMin())
	}
	if channel.GetDigitalMax() < math.MinInt32 || channel.GetDigitalMax() > math.MaxInt32 {
		return domain.ChannelDef{}, fmt.Errorf("digital_max out of range: %d", channel.GetDigitalMax())
	}
	dataType, err := dataTypeFromProto(channel.GetDataType())
	if err != nil {
		return domain.ChannelDef{}, err
	}
	return domain.ChannelDef{
		CoilType: int(channel.CoilType), Bad: channel.Bad, Location: locationFromProto(channel.Location), SamplesPerRecord: int(channel.GetSamplesPerRecord()), ChannelID: uint16(channel.GetChannelId()),
		Label:       channel.GetLabel(),
		Type:        channel.GetType(),
		Unit:        channel.GetUnit(),
		SampleRate:  channel.GetSampleRate(),
		DataType:    dataType,
		PhysicalMin: channel.GetPhysicalMin(),
		PhysicalMax: channel.GetPhysicalMax(),
		DigitalMin:  int32(channel.GetDigitalMin()),
		DigitalMax:  int32(channel.GetDigitalMax()),
		Prefilter:   channel.GetPrefilter(),
		Transducer:  channel.GetTransducer(),
	}, nil
}

func channelsFromProto(channels []*protocolv1.ChannelDefinition) ([]domain.ChannelDef, error) {
	out := make([]domain.ChannelDef, 0, len(channels))
	for i, channel := range channels {
		converted, err := channelFromProto(channel)
		if err != nil {
			return nil, fmt.Errorf("channel[%d]: %w", i, err)
		}
		out = append(out, converted)
	}
	return out, nil
}

func attrsToProto(attrs domain.StudyAttrs) *protocolv1.StudyAttributes {
	return &protocolv1.StudyAttributes{
		Lab:                   attrs.Lab,
		Paradigm:              attrs.Paradigm,
		DeviceType:            attrs.DeviceType,
		Population:            attrs.Population,
		Condition:             attrs.Condition,
		Session:               attrs.Session,
		PrincipalInvestigator: attrs.PrincipalInvestigator,
		DeviceSerial:          attrs.DeviceSerial,
		SamplingRate:          attrs.SamplingRate,
		EthicsApproval:        attrs.EthicsApproval,
		Custom:                cloneStringMap(attrs.Custom),
	}
}

func attrsFromProto(attrs *protocolv1.StudyAttributes) domain.StudyAttrs {
	if attrs == nil {
		return domain.StudyAttrs{}
	}
	return domain.StudyAttrs{
		Lab:                   attrs.GetLab(),
		Paradigm:              attrs.GetParadigm(),
		DeviceType:            attrs.GetDeviceType(),
		Population:            attrs.GetPopulation(),
		Condition:             attrs.GetCondition(),
		Session:               attrs.GetSession(),
		PrincipalInvestigator: attrs.GetPrincipalInvestigator(),
		DeviceSerial:          attrs.GetDeviceSerial(),
		SamplingRate:          attrs.GetSamplingRate(),
		EthicsApproval:        attrs.GetEthicsApproval(),
		Custom:                cloneStringMap(attrs.GetCustom()),
	}
}

func sourceFileToProto(source *domain.SourceFileProvenance) *protocolv1.SourceFileMetadata {
	if source == nil {
		return nil
	}
	return &protocolv1.SourceFileMetadata{
		OriginalName:     source.OriginalName,
		SourceUri:        source.SourceURI,
		Format:           source.Format,
		Sha256:           source.SHA256,
		SizeBytes:        source.SizeBytes,
		ImportedBy:       source.ImportedBy,
		SoftwareVersion:  source.SoftwareVersion,
		ImportedAtUnixMs: unixMilli(source.ImportedAt),
		ModifiedAtUnixMs: unixMilli(source.ModifiedAt),
	}
}

func sourceFileFromProto(source *protocolv1.SourceFileMetadata) *domain.SourceFileMetadata {
	if source == nil {
		return nil
	}
	return &domain.SourceFileMetadata{
		OriginalName:    source.GetOriginalName(),
		SourceURI:       source.GetSourceUri(),
		Format:          source.GetFormat(),
		SHA256:          source.GetSha256(),
		SizeBytes:       source.GetSizeBytes(),
		ModifiedAt:      timeFromUnixMilli(source.GetModifiedAtUnixMs()),
		ImportedAt:      timeFromUnixMilli(source.GetImportedAtUnixMs()),
		ImportedBy:      source.GetImportedBy(),
		SoftwareVersion: source.GetSoftwareVersion(),
	}
}

func studyToProto(study *domain.StudyMetadata) *protocolv1.Study {
	if study == nil {
		return nil
	}
	channels := make([]*protocolv1.ChannelDefinition, 0, len(study.Channels))
	for _, channel := range study.Channels {
		channels = append(channels, channelToProto(channel))
	}
	var start *int64
	if !study.RecordStartTime.IsZero() {
		us := study.RecordStartTime.UnixMicro()
		start = &us
	}
	return &protocolv1.Study{RecordStartUnixUs: start, DataRecordDurSec: study.DataRecordDurSec, IngestState: study.IngestState,
		Modalities: study.Modalities, FirstSample: study.FirstSample, MeasurementTime: study.MeasurementTime, Geometry: geometryToProto(study.Geometry),
		StudyId:         study.StudyID,
		SubjectId:       study.SubjectID,
		PatientId:       study.PatientID,
		Name:            study.Name,
		Attributes:      attrsToProto(study.Attributes),
		Channels:        channels,
		SourceFile:      sourceFileToProto(study.SourceFile),
		StartIndex:      study.StartIndex,
		EndIndex:        study.EndIndex,
		NumSamples:      uint64(maxInt64(study.NumSamples, 0)),
		CreatedAtUnixMs: unixMilli(study.CreatedAt),
	}
}

func eventToProto(event domain.Event) *protocolv1.Event {
	return &protocolv1.Event{
		EventId:     event.EventID,
		Type:        event.Type,
		OnsetUs:     event.Onset,
		DurationUs:  event.Duration,
		ChannelId:   uint32(event.ChannelID),
		Code:        event.Code,
		Description: event.Description,
		TrialId:     event.TrialID,
		Source:      event.Source,
		Confidence:  event.Confidence,
		Attributes:  cloneStringMap(event.Attributes),
	}
}

func eventFromProto(event *protocolv1.Event) (domain.Event, error) {
	if event == nil {
		return domain.Event{}, fmt.Errorf("event is required")
	}
	if event.GetChannelId() > math.MaxUint16 {
		return domain.Event{}, fmt.Errorf("channel_id out of range: %d", event.GetChannelId())
	}
	return domain.Event{
		EventID:     event.GetEventId(),
		Type:        event.GetType(),
		Onset:       event.GetOnsetUs(),
		Duration:    event.GetDurationUs(),
		ChannelID:   uint16(event.GetChannelId()),
		Code:        event.GetCode(),
		Description: event.GetDescription(),
		TrialID:     event.GetTrialId(),
		Source:      event.GetSource(),
		Confidence:  event.GetConfidence(),
		Attributes:  cloneStringMap(event.GetAttributes()),
	}, nil
}

func eventsFromProto(events []*protocolv1.Event) ([]domain.Event, error) {
	out := make([]domain.Event, 0, len(events))
	for i, event := range events {
		converted, err := eventFromProto(event)
		if err != nil {
			return nil, fmt.Errorf("event[%d]: %w", i, err)
		}
		out = append(out, converted)
	}
	return out, nil
}

func dataTypeToProto(dataType uint8) protocolv1.DataType {
	switch dataType {
	case domain.DataTypeADC_RAW_INT16:
		return protocolv1.DataType_DATA_TYPE_INT16
	case domain.DataTypeADC_RAW_INT24:
		return protocolv1.DataType_DATA_TYPE_INT24
	case domain.DataTypeFLOAT32:
		return protocolv1.DataType_DATA_TYPE_FLOAT32
	case domain.DataTypeFLOAT64:
		return protocolv1.DataType_DATA_TYPE_FLOAT64
	case domain.DataTypeINT64:
		return protocolv1.DataType_DATA_TYPE_INT64
	default:
		return protocolv1.DataType_DATA_TYPE_UNSPECIFIED
	}
}

func dataTypeFromProto(dataType protocolv1.DataType) (uint8, error) {
	switch dataType {
	case protocolv1.DataType_DATA_TYPE_INT16:
		return domain.DataTypeADC_RAW_INT16, nil
	case protocolv1.DataType_DATA_TYPE_INT24:
		return domain.DataTypeADC_RAW_INT24, nil
	case protocolv1.DataType_DATA_TYPE_FLOAT32:
		return domain.DataTypeFLOAT32, nil
	case protocolv1.DataType_DATA_TYPE_FLOAT64:
		return domain.DataTypeFLOAT64, nil
	case protocolv1.DataType_DATA_TYPE_INT64:
		return domain.DataTypeINT64, nil
	default:
		return 0, fmt.Errorf("unsupported data type %s", dataType)
	}
}

func blockCodecFromProto(codec protocolv1.BlockCodec) (eegcodec.BlockCodec, error) {
	if codec == protocolv1.BlockCodec_BLOCK_CODEC_UNSPECIFIED {
		return eegcodec.BlockCodecBalanced, nil
	}
	value := eegcodec.BlockCodec(int(codec) - 1)
	if !eegcodec.ValidBlockCodec(value) {
		return 0, fmt.Errorf("unsupported block codec %s", codec)
	}
	return value, nil
}

func decodeSampleBytes(dataType protocolv1.DataType, count uint32, raw []byte) (any, error) {
	width := map[protocolv1.DataType]int{
		protocolv1.DataType_DATA_TYPE_INT16:   2,
		protocolv1.DataType_DATA_TYPE_INT24:   4,
		protocolv1.DataType_DATA_TYPE_FLOAT32: 4,
		protocolv1.DataType_DATA_TYPE_FLOAT64: 8,
		protocolv1.DataType_DATA_TYPE_INT64:   8,
	}[dataType]
	if width == 0 {
		return nil, fmt.Errorf("unsupported data type %s", dataType)
	}
	if uint64(count)*uint64(width) != uint64(len(raw)) {
		return nil, fmt.Errorf("sample data size mismatch: got %d want %d", len(raw), uint64(count)*uint64(width))
	}
	switch dataType {
	case protocolv1.DataType_DATA_TYPE_INT16:
		out := make([]int16, count)
		for i := range out {
			out[i] = int16(binary.LittleEndian.Uint16(raw[i*2:]))
		}
		return out, nil
	case protocolv1.DataType_DATA_TYPE_INT24:
		out := make([]int32, count)
		for i := range out {
			out[i] = int32(binary.LittleEndian.Uint32(raw[i*4:]))
		}
		return out, nil
	case protocolv1.DataType_DATA_TYPE_FLOAT32:
		out := make([]float32, count)
		for i := range out {
			out[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
		}
		return out, nil
	case protocolv1.DataType_DATA_TYPE_FLOAT64:
		out := make([]float64, count)
		for i := range out {
			out[i] = math.Float64frombits(binary.LittleEndian.Uint64(raw[i*8:]))
		}
		return out, nil
	case protocolv1.DataType_DATA_TYPE_INT64:
		out := make([]int64, count)
		for i := range out {
			out[i] = int64(binary.LittleEndian.Uint64(raw[i*8:]))
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported data type %s", dataType)
	}
}

func encodeSampleBytes(data any) ([]byte, uint32, protocolv1.DataType, error) {
	switch values := data.(type) {
	case []int16:
		out := make([]byte, len(values)*2)
		for i, value := range values {
			binary.LittleEndian.PutUint16(out[i*2:], uint16(value))
		}
		return out, uint32(len(values)), protocolv1.DataType_DATA_TYPE_INT16, nil
	case []int32:
		out := make([]byte, len(values)*4)
		for i, value := range values {
			binary.LittleEndian.PutUint32(out[i*4:], uint32(value))
		}
		return out, uint32(len(values)), protocolv1.DataType_DATA_TYPE_INT24, nil
	case []float32:
		out := make([]byte, len(values)*4)
		for i, value := range values {
			binary.LittleEndian.PutUint32(out[i*4:], math.Float32bits(value))
		}
		return out, uint32(len(values)), protocolv1.DataType_DATA_TYPE_FLOAT32, nil
	case []float64:
		out := make([]byte, len(values)*8)
		for i, value := range values {
			binary.LittleEndian.PutUint64(out[i*8:], math.Float64bits(value))
		}
		return out, uint32(len(values)), protocolv1.DataType_DATA_TYPE_FLOAT64, nil
	case []int64:
		out := make([]byte, len(values)*8)
		for i, value := range values {
			binary.LittleEndian.PutUint64(out[i*8:], uint64(value))
		}
		return out, uint32(len(values)), protocolv1.DataType_DATA_TYPE_INT64, nil
	default:
		return nil, 0, protocolv1.DataType_DATA_TYPE_UNSPECIFIED, fmt.Errorf("unsupported sample type %T", data)
	}
}

func cloneStringMap(source map[string]string) map[string]string {
	if len(source) == 0 {
		return nil
	}
	out := make(map[string]string, len(source))
	for key, value := range source {
		out[key] = value
	}
	return out
}

func unixMilli(value time.Time) int64 {
	if value.IsZero() {
		return 0
	}
	return value.UnixMilli()
}

func timeFromUnixMilli(value int64) time.Time {
	if value == 0 {
		return time.Time{}
	}
	return time.UnixMilli(value).UTC()
}

func maxInt64(value, minimum int64) int64 {
	if value < minimum {
		return minimum
	}
	return value
}

func protoSpans(ranges []domain.IndexRange) []*protocolv1.SampleSpan {
	spans := make([]*protocolv1.SampleSpan, len(ranges))
	for i, r := range ranges {
		spans[i] = &protocolv1.SampleSpan{StartIndex: r.Start, SampleCount: r.End - r.Start}
	}
	return spans
}
