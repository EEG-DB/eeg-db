package tcpapi

import (
	"context"

	"fmt"
	"math"
	"net"
	"sort"
	"time"

	"github.com/EEG-DB/eeg-db/pkg/audit"
	protocolv1 "github.com/EEG-DB/eeg-db/proto/gen/go/eegdb/v1"
	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"google.golang.org/protobuf/proto"
)

func (s *protobufSession) handleProtobufCreateStudy(ctx context.Context, conn net.Conn, request *protocolv1.CreateStudyRequest) (*protocolv1.Envelope, error) {
	if request.GetName() == "" {
		return nil, invalidProtobufRequest("name is required")
	}
	channels, err := channelsFromProto(request.GetChannels())
	if err != nil {
		return nil, invalidProtobufRequest("%v", err)
	}
	geometry, err := geometryFromProto(request.Geometry)
	if err != nil {
		return nil, err
	}
	source := sourceFileFromProto(request.GetSourceFile())
	var provenance *domain.SourceFileProvenance
	if source != nil {
		provenance = (&domain.Study{SourceFile: source}).Metadata().SourceFile
	}
	study := &domain.StudyMetadata{
		Modalities: request.Modalities, FirstSample: request.FirstSample, MeasurementTime: request.MeasurementTime, Geometry: geometry,
		Name:       request.GetName(),
		SubjectID:  request.GetSubjectId(),
		PatientID:  request.GetPatientId(),
		Attributes: attrsFromProto(request.GetAttributes()),
		Channels:   channels,
		SourceFile: provenance,
	}
	if request.RecordStartUnixUs != nil {
		study.RecordStartTime = time.UnixMicro(request.GetRecordStartUnixUs()).UTC()
	}
	dur := request.GetDataRecordDurSec()
	if dur < 0 || math.IsNaN(dur) || math.IsInf(dur, 0) {
		return nil, invalidProtobufRequest("invalid record duration")
	}
	study.DataRecordDurSec = dur
	study, err = s.services.CreateStudyMetadata(ctx, study)
	if err != nil {
		return nil, protobufServiceError(err)
	}
	s.auditMutation(conn, audit.ActionCreateStudy, study.StudyID, map[string]interface{}{
		"channel_count": len(study.Channels),
	})
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_CreateStudyResponse{
		CreateStudyResponse: &protocolv1.CreateStudyResponse{Study: studyToProto(study)},
	}}, nil
}

func (s *protobufSession) handleProtobufListStudies(ctx context.Context, conn net.Conn) (*protocolv1.Envelope, error) {
	metadata, err := s.services.ListStudyMetadata(ctx)
	if err != nil {
		return nil, protobufServiceError(err)
	}
	studies := make([]*protocolv1.Study, 0, len(metadata))
	for _, study := range metadata {
		studies = append(studies, studyToProto(study))
	}
	s.audit(audit.Event{Action: audit.ActionListStudies, Detail: map[string]interface{}{
		"protocol": "tcp", "database_id": s.databaseID, "remote_addr": conn.RemoteAddr().String(), "count": len(studies),
	}})
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_ListStudiesResponse{
		ListStudiesResponse: &protocolv1.ListStudiesResponse{Studies: studies},
	}}, nil
}

func (s *protobufSession) handleProtobufGetStudy(ctx context.Context, conn net.Conn, request *protocolv1.GetStudyRequest) (*protocolv1.Envelope, error) {
	if request.GetStudyId() == "" {
		return nil, invalidProtobufRequest("study_id is required")
	}
	var token string
	if request.GetIncludeCoverage() || request.GetIncludeTransferToken() {
		value, err := s.services.TransferToken(ctx, request.GetStudyId())
		if err != nil {
			return nil, protobufServiceError(err)
		}
		token = value
	}
	study, err := s.services.GetStudyMetadata(ctx, request.GetStudyId())
	if err != nil {
		return nil, protobufServiceError(err)
	}
	result := studyToProto(study)
	if request.GetIncludeCoverage() {
		ranges, err := s.services.SignalCoverage(ctx, study.StudyID)
		if err != nil {
			return nil, protobufServiceError(err)
		}
		for _, ch := range result.Channels {
			spans := ranges[uint16(ch.ChannelId)]
			var start, end uint64
			if len(spans) > 0 {
				start, end = spans[0].Start, spans[len(spans)-1].End
			}
			ch.StartIndex, ch.EndIndexExclusive = &start, &end
			ch.Spans = protoSpans(spans)
			for _, r := range spans {
				ch.ValidCount += r.End - r.Start
			}
		}
	}
	s.audit(audit.Event{Action: audit.ActionGetStudy, StudyID: request.GetStudyId(), Detail: map[string]interface{}{
		"protocol": "tcp", "database_id": s.databaseID, "remote_addr": conn.RemoteAddr().String(),
	}})
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_GetStudyResponse{
		GetStudyResponse: &protocolv1.GetStudyResponse{Study: result, TransferToken: token},
	}}, nil
}

func (s *protobufSession) handleProtobufSearchStudies(ctx context.Context, conn net.Conn, request *protocolv1.SearchStudiesRequest) (*protocolv1.Envelope, error) {
	studies, err := s.services.FindStudyMetadata(ctx, request.GetAttributes())
	if err != nil {
		return nil, protobufServiceError(err)
	}
	out := make([]*protocolv1.Study, 0, len(studies))
	for _, study := range studies {
		out = append(out, studyToProto(study))
	}
	s.audit(audit.Event{Action: audit.ActionSearchStudies, Detail: map[string]interface{}{
		"protocol": "tcp", "database_id": s.databaseID, "remote_addr": conn.RemoteAddr().String(), "attrs": request.GetAttributes(), "count": len(out),
	}})
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_SearchStudiesResponse{
		SearchStudiesResponse: &protocolv1.SearchStudiesResponse{Studies: out},
	}}, nil
}

func (s *protobufSession) handleProtobufUpdateStudy(ctx context.Context, conn net.Conn, request *protocolv1.UpdateStudyRequest) (*protocolv1.Envelope, error) {
	if request.GetStudyId() == "" {
		return nil, invalidProtobufRequest("study_id is required")
	}
	update := domain.StudyMetadataUpdate{
		Name: request.Name, SubjectID: request.SubjectId, PatientID: request.PatientId,
	}
	if request.GetAttributes() != nil {
		attrs := attrsFromProto(request.GetAttributes())
		update.Attributes = &attrs
	}
	if request.GetChannels() != nil {
		return nil, invalidProtobufRequest("channel definitions are immutable after study creation")
	}
	if request.GetIngestState() != "" && request.GetIngestState() != "importing" && request.GetIngestState() != "ready" && request.GetIngestState() != "failed" {
		return nil, invalidProtobufRequest("invalid ingest_state")
	}

	if request.GetIngestState() != "" {
		if err := s.services.ResearchService.SetIngestState(ctx, request.GetStudyId(), request.GetIngestState(), request.GetIngestError()); err != nil {
			return nil, protobufServiceError(err)
		}
	}
	study, err := s.services.UpdateStudyMetadata(ctx, request.GetStudyId(), update)
	if err != nil {
		return nil, protobufServiceError(err)
	}
	s.auditMutation(conn, audit.ActionUpdateStudy, request.GetStudyId(), map[string]interface{}{
		"subject_id_changed": request.SubjectId != nil, "patient_id_changed": request.PatientId != nil,
		"name_changed": request.Name != nil, "attributes_changed": request.GetAttributes() != nil,
	})
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_UpdateStudyResponse{
		UpdateStudyResponse: &protocolv1.UpdateStudyResponse{Study: studyToProto(study)},
	}}, nil
}

func (s *protobufSession) handleProtobufDeleteStudy(ctx context.Context, conn net.Conn, request *protocolv1.DeleteStudyRequest) (*protocolv1.Envelope, error) {
	if request.GetStudyId() == "" {
		return nil, invalidProtobufRequest("study_id is required")
	}
	if err := s.services.DeleteStudy(ctx, request.GetStudyId()); err != nil {
		return nil, protobufServiceError(err)
	}
	s.auditMutation(conn, audit.ActionDeleteStudy, request.GetStudyId(), nil)
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_DeleteStudyResponse{
		DeleteStudyResponse: &protocolv1.DeleteStudyResponse{StudyId: request.GetStudyId()},
	}}, nil
}

func (s *protobufSession) handleProtobufWriteSample(ctx context.Context, conn net.Conn, request *protocolv1.WriteSampleRequest) (*protocolv1.Envelope, error) {
	if request.GetStudyId() == "" {
		return nil, invalidProtobufRequest("study_id is required")
	}
	if request.GetChannelId() > math.MaxUint16 {
		return nil, invalidProtobufRequest("channel_id out of range: %d", request.GetChannelId())
	}
	if request.GetValue() < math.MinInt16 || request.GetValue() > math.MaxInt16 {
		return nil, invalidProtobufRequest("value out of range: %d", request.GetValue())
	}
	if err := s.services.WriteSample(ctx, request.GetStudyId(), uint16(request.GetChannelId()), request.GetSampleIndex(), int16(request.GetValue())); err != nil {
		return nil, protobufServiceError(err)
	}
	s.writeMu.Lock()
	s.writeCount++
	s.writeMu.Unlock()
	s.auditMutation(conn, audit.ActionWriteSamples, request.GetStudyId(), map[string]interface{}{
		"channel_id": request.GetChannelId(), "start_index": request.GetSampleIndex(), "count": 1, "data_type": "int16",
	})
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_WriteSampleResponse{
		WriteSampleResponse: &protocolv1.WriteSampleResponse{Written: 1},
	}}, nil
}

func (s *protobufSession) handleProtobufWriteBatch(ctx context.Context, conn net.Conn, request *protocolv1.WriteBatchRequest) (*protocolv1.Envelope, error) {
	if request.GetStudyId() == "" {
		return nil, invalidProtobufRequest("study_id is required")
	}
	if request.GetChannelId() > math.MaxUint16 {
		return nil, invalidProtobufRequest("channel_id out of range: %d", request.GetChannelId())
	}
	dataType, err := dataTypeFromProto(request.GetDataType())
	if err != nil {
		return nil, invalidProtobufRequest("%v", err)
	}
	samples, err := decodeSampleBytes(request.GetDataType(), request.GetSampleCount(), request.GetSamplesLe())
	if err != nil {
		return nil, invalidProtobufRequest("%v", err)
	}
	batch, err := domain.NewSampleBatch(dataType, samples)
	if err != nil {
		return nil, invalidProtobufRequest("%v", err)
	}
	written, err := s.services.WriteContinuousBatch(ctx, request.GetStudyId(), uint16(request.GetChannelId()), request.GetStartIndex(), batch)
	if err != nil {
		return nil, protobufServiceError(err)
	}
	s.writeMu.Lock()
	s.writeCount += uint64(written)
	s.writeMu.Unlock()
	s.auditMutation(conn, audit.ActionWriteSamples, request.GetStudyId(), map[string]interface{}{
		"channel_id": request.GetChannelId(), "start_index": request.GetStartIndex(),
		"count": written, "data_type": request.GetDataType().String(),
	})
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_WriteBatchResponse{
		WriteBatchResponse: &protocolv1.WriteBatchResponse{Written: uint32(written)},
	}}, nil
}

func (s *protobufSession) handleProtobufFlushStudy(ctx context.Context, conn net.Conn, request *protocolv1.FlushStudyRequest) (*protocolv1.Envelope, error) {
	if request.GetStudyId() == "" {
		return nil, invalidProtobufRequest("study_id is required")
	}
	if err := s.services.FlushMemTable(ctx, request.GetStudyId()); err != nil {
		return nil, protobufServiceError(err)
	}
	s.auditMutation(conn, audit.ActionFlushStudy, request.GetStudyId(), nil)
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_FlushStudyResponse{
		FlushStudyResponse: &protocolv1.FlushStudyResponse{StudyId: request.GetStudyId()},
	}}, nil
}

func (s *protobufSession) handleProtobufWriteEvents(ctx context.Context, conn net.Conn, request *protocolv1.WriteEventsRequest) (*protocolv1.Envelope, error) {
	if request.GetStudyId() == "" {
		return nil, invalidProtobufRequest("study_id is required")
	}
	events, err := eventsFromProto(request.GetEvents())
	if err != nil {
		return nil, invalidProtobufRequest("%v", err)
	}
	if err := s.services.AppendEvents(ctx, request.GetStudyId(), events); err != nil {
		return nil, protobufServiceError(err)
	}
	s.auditMutation(conn, audit.ActionWriteEvents, request.GetStudyId(), map[string]interface{}{"count": len(events)})
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_WriteEventsResponse{
		WriteEventsResponse: &protocolv1.WriteEventsResponse{Written: uint32(len(events))},
	}}, nil
}

func (s *protobufSession) handleProtobufReadEvents(ctx context.Context, conn net.Conn, request *protocolv1.ReadEventsRequest) (*protocolv1.Envelope, error) {
	if request.GetStudyId() == "" {
		return nil, invalidProtobufRequest("study_id is required")
	}
	filter, err := eventFilterFromProto(request.GetFilter())
	if err != nil {
		return nil, invalidProtobufRequest("%v", err)
	}
	pageSize, offset := request.GetPageSize(), request.GetOffset()
	var token string
	if pageSize == 0 {
		if offset != 0 || request.GetTransferToken() != "" {
			return nil, invalidProtobufRequest("page_size required for continuation")
		}
	} else {
		if pageSize > 4096 || offset > math.MaxInt64-4096 {
			return nil, invalidProtobufRequest("invalid event page size or offset")
		}
		token, err = s.services.TransferToken(ctx, request.GetStudyId())
		if err != nil {
			return nil, protobufServiceError(err)
		}
		if (offset != 0 || request.GetTransferToken() != "") && token != request.GetTransferToken() {
			return nil, invalidProtobufRequest("study changed during event read")
		}
		filter.Offset, filter.Limit = offset, pageSize+1
	}
	events, err := s.services.QueryEvents(ctx, request.GetStudyId(), filter)
	if err != nil {
		return nil, protobufServiceError(err)
	}
	if pageSize > 0 {
		after, err := s.services.TransferToken(ctx, request.GetStudyId())
		if err != nil {
			return nil, protobufServiceError(err)
		}
		if after != token {
			return nil, invalidProtobufRequest("study changed during event read")
		}
	}
	out := make([]*protocolv1.Event, 0, len(events))
	var next uint64
	size := 0
	for _, event := range events {
		item := eventToProto(event)
		// Include the repeated field tag and length, with headroom for the envelope.
		size += proto.Size(item) + 6
		if pageSize > 0 && (len(out) == int(pageSize) || size > int(ProtobufMaxEnvelopeSize)-4096) {
			if len(out) == 0 {
				return nil, invalidProtobufRequest("single event exceeds frame limit")
			}
			next = offset + uint64(len(out))
			break
		}
		out = append(out, item)
	}
	s.audit(audit.Event{Action: audit.ActionQueryEvents, StudyID: request.GetStudyId(), Detail: map[string]interface{}{
		"protocol": "tcp", "database_id": s.databaseID, "remote_addr": conn.RemoteAddr().String(), "count": len(out),
	}})
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_ReadEventsResponse{
		ReadEventsResponse: &protocolv1.ReadEventsResponse{Events: out, NextOffset: next, TransferToken: token},
	}}, nil
}

func eventFilterFromProto(filter *protocolv1.EventFilter) (domain.QueryEventsFilter, error) {
	if filter == nil {
		return domain.QueryEventsFilter{}, nil
	}
	out := domain.QueryEventsFilter{
		CodePrefix: filter.GetCodePrefix(),
		Type:       filter.GetType(),
		TrialID:    filter.GetTrialId(),
		Source:     filter.GetSource(),
	}
	if filter.StartUs != nil {
		out.StartUS = filter.GetStartUs()
	}
	if filter.EndUs != nil {
		out.EndUS = filter.GetEndUs()
	}
	if filter.ChannelId != nil {
		if filter.GetChannelId() > math.MaxUint16 {
			return domain.QueryEventsFilter{}, fmt.Errorf("channel_id out of range: %d", filter.GetChannelId())
		}
		value := uint16(filter.GetChannelId())
		out.ChannelID = &value
	}
	return out, nil
}

func (s *protobufSession) handleProtobufStats(ctx context.Context) (*protocolv1.Envelope, error) {
	ids, err := s.services.ListStudies(ctx)
	if err != nil {
		return nil, protobufServiceError(err)
	}
	response := &protocolv1.StatsResponse{StudyCount: uint64(len(ids))}
	storage, err := s.services.StorageStats(ctx)
	if err != nil {
		return nil, protobufServiceError(err)
	}
	response.ReferencedSstableCount = uint64(storage.ReferencedSSTables)
	response.ReferencedSstableBytes = nonNegativeUint64(storage.ReferencedBytes)

	memtables := s.services.MemTableStats()
	sizes := memtables.Sizes
	records := memtables.Records
	memtableIDs := make([]string, 0, len(sizes)+len(records))
	seen := make(map[string]struct{}, len(sizes)+len(records))
	for id := range sizes {
		seen[id] = struct{}{}
		memtableIDs = append(memtableIDs, id)
	}
	for id := range records {
		if _, ok := seen[id]; !ok {
			memtableIDs = append(memtableIDs, id)
		}
	}
	sort.Strings(memtableIDs)
	for _, id := range memtableIDs {
		response.Memtables = append(response.Memtables, &protocolv1.MemTableStats{
			StudyId: id, SizeBytes: sizes[id], RecordCount: records[id],
		})
	}
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_StatsResponse{StatsResponse: response}}, nil
}

func nonNegativeUint64(value int64) uint64 {
	if value < 0 {
		return 0
	}
	return uint64(value)
}

func (s *protobufSession) auditMutation(conn net.Conn, action audit.Action, studyID string, detail map[string]interface{}) {
	if detail == nil {
		detail = make(map[string]interface{})
	}
	detail["protocol"] = "tcp"
	detail["database_id"] = s.databaseID
	if conn != nil && conn.RemoteAddr() != nil {
		detail["remote_addr"] = conn.RemoteAddr().String()
	}
	s.audit(audit.Event{Action: action, StudyID: studyID, Detail: detail})
}

func (s *protobufSession) audit(event audit.Event) {
	if event.Detail == nil {
		event.Detail = make(map[string]interface{})
	}
	event.Detail["user_id"] = s.userID
	event.Detail["username"] = s.username
	event.Detail["role"] = s.role
	s.services.Audit(event)
}
