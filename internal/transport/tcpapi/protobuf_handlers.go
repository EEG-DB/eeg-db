package tcpapi

import (
	"context"
	"fmt"
	"math"
	"net"
	"sort"
	"time"

	protocolv1 "github.com/eegdb/eegdb/internal/gen/eegdb/v1"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/idgen"
)

func (s *protobufSession) handleProtobufCreateStudy(ctx context.Context, request *protocolv1.CreateStudyRequest) (*protocolv1.Envelope, error) {
	if request.GetName() == "" {
		return nil, invalidProtobufRequest("name is required")
	}
	channels, err := channelsFromProto(request.GetChannels())
	if err != nil {
		return nil, invalidProtobufRequest("%v", err)
	}
	studyID, err := idgen.GenerateStudyID()
	if err != nil {
		return nil, protobufServiceError(err)
	}
	source := sourceFileFromProto(request.GetSourceFile())
	if source != nil {
		if source.ImportedAt.IsZero() {
			source.ImportedAt = time.Now().UTC()
		}
		if source.SoftwareVersion == "" {
			source.SoftwareVersion = domain.EEGDBVersion
		}
	}
	study := &domain.Study{
		StudyID:    studyID,
		Name:       request.GetName(),
		Attributes: attrsFromProto(request.GetAttributes()),
		Channels:   channels,
		SourceFile: source,
		CreatedAt:  time.Now().UTC(),
	}
	if err := s.services.CreateStudy(ctx, study); err != nil {
		return nil, protobufServiceError(err)
	}
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_CreateStudyResponse{
		CreateStudyResponse: &protocolv1.CreateStudyResponse{Study: studyToProto(study)},
	}}, nil
}

func (s *protobufSession) handleProtobufListStudies(ctx context.Context, conn net.Conn) (*protocolv1.Envelope, error) {
	ids, err := s.services.ListStudies(ctx)
	if err != nil {
		return nil, protobufServiceError(err)
	}
	studies := make([]*protocolv1.Study, 0, len(ids))
	for _, id := range ids {
		study, err := s.services.GetStudy(ctx, id)
		if err != nil {
			s.logger.Warn("list studies get failed", "study_id", id, "err", err)
			continue
		}
		studies = append(studies, studyToProto(study))
	}
	s.services.Audit("list_studies", "", map[string]interface{}{
		"protocol": "tcp", "database_id": s.databaseID, "remote_addr": conn.RemoteAddr().String(), "count": len(studies),
	})
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_ListStudiesResponse{
		ListStudiesResponse: &protocolv1.ListStudiesResponse{Studies: studies},
	}}, nil
}

func (s *protobufSession) handleProtobufGetStudy(ctx context.Context, conn net.Conn, request *protocolv1.GetStudyRequest) (*protocolv1.Envelope, error) {
	if request.GetStudyId() == "" {
		return nil, invalidProtobufRequest("study_id is required")
	}
	study, err := s.services.GetStudy(ctx, request.GetStudyId())
	if err != nil {
		return nil, protobufServiceError(err)
	}
	s.services.Audit("get_study", request.GetStudyId(), map[string]interface{}{
		"protocol": "tcp", "database_id": s.databaseID, "remote_addr": conn.RemoteAddr().String(),
	})
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_GetStudyResponse{
		GetStudyResponse: &protocolv1.GetStudyResponse{Study: studyToProto(study)},
	}}, nil
}

func (s *protobufSession) handleProtobufSearchStudies(ctx context.Context, conn net.Conn, request *protocolv1.SearchStudiesRequest) (*protocolv1.Envelope, error) {
	studies, err := s.services.FindStudies(ctx, request.GetAttributes())
	if err != nil {
		return nil, protobufServiceError(err)
	}
	out := make([]*protocolv1.Study, 0, len(studies))
	for _, study := range studies {
		out = append(out, studyToProto(study))
	}
	s.services.Audit("search_studies", "", map[string]interface{}{
		"protocol": "tcp", "database_id": s.databaseID, "remote_addr": conn.RemoteAddr().String(), "attrs": request.GetAttributes(), "count": len(out),
	})
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_SearchStudiesResponse{
		SearchStudiesResponse: &protocolv1.SearchStudiesResponse{Studies: out},
	}}, nil
}

func (s *protobufSession) handleProtobufUpdateStudy(ctx context.Context, request *protocolv1.UpdateStudyRequest) (*protocolv1.Envelope, error) {
	if request.GetStudyId() == "" {
		return nil, invalidProtobufRequest("study_id is required")
	}
	study, err := s.services.GetStudy(ctx, request.GetStudyId())
	if err != nil {
		return nil, protobufServiceError(err)
	}
	if request.GetName() != "" {
		study.Name = request.GetName()
	}
	if request.GetAttributes() != nil {
		study.Attributes = attrsFromProto(request.GetAttributes())
	}
	if request.GetChannels() != nil {
		channels, err := channelsFromProto(request.GetChannels())
		if err != nil {
			return nil, invalidProtobufRequest("%v", err)
		}
		study.Channels = channels
	}
	if err := s.services.UpdateStudy(ctx, study); err != nil {
		return nil, protobufServiceError(err)
	}
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_UpdateStudyResponse{
		UpdateStudyResponse: &protocolv1.UpdateStudyResponse{Study: studyToProto(study)},
	}}, nil
}

func (s *protobufSession) handleProtobufDeleteStudy(ctx context.Context, conn net.Conn, request *protocolv1.DeleteStudyRequest) (*protocolv1.Envelope, error) {
	if request.GetStudyId() == "" {
		return nil, invalidProtobufRequest("study_id is required")
	}
	if err := s.services.DeleteStudyWithAuditDetail(ctx, request.GetStudyId(), map[string]interface{}{
		"protocol": "tcp", "database_id": s.databaseID, "remote_addr": conn.RemoteAddr().String(),
	}); err != nil {
		return nil, protobufServiceError(err)
	}
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_DeleteStudyResponse{
		DeleteStudyResponse: &protocolv1.DeleteStudyResponse{StudyId: request.GetStudyId()},
	}}, nil
}

func (s *protobufSession) handleProtobufWriteSample(ctx context.Context, request *protocolv1.WriteSampleRequest) (*protocolv1.Envelope, error) {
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
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_WriteSampleResponse{
		WriteSampleResponse: &protocolv1.WriteSampleResponse{Written: 1},
	}}, nil
}

func (s *protobufSession) handleProtobufWriteBatch(ctx context.Context, request *protocolv1.WriteBatchRequest) (*protocolv1.Envelope, error) {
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
	written, err := s.services.WriteContinuousBatch(ctx, request.GetStudyId(), uint16(request.GetChannelId()), request.GetStartIndex(), dataType, samples)
	if err != nil {
		return nil, protobufServiceError(err)
	}
	s.writeMu.Lock()
	s.writeCount += uint64(written)
	s.writeMu.Unlock()
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_WriteBatchResponse{
		WriteBatchResponse: &protocolv1.WriteBatchResponse{Written: uint32(written)},
	}}, nil
}

func (s *protobufSession) handleProtobufFlushStudy(ctx context.Context, request *protocolv1.FlushStudyRequest) (*protocolv1.Envelope, error) {
	if request.GetStudyId() == "" {
		return nil, invalidProtobufRequest("study_id is required")
	}
	if err := s.services.FlushMemTable(ctx, request.GetStudyId()); err != nil {
		return nil, protobufServiceError(err)
	}
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_FlushStudyResponse{
		FlushStudyResponse: &protocolv1.FlushStudyResponse{StudyId: request.GetStudyId()},
	}}, nil
}

func (s *protobufSession) handleProtobufWriteEvents(ctx context.Context, request *protocolv1.WriteEventsRequest) (*protocolv1.Envelope, error) {
	if request.GetStudyId() == "" {
		return nil, invalidProtobufRequest("study_id is required")
	}
	events, err := eventsFromProto(request.GetEvents())
	if err != nil {
		return nil, invalidProtobufRequest("%v", err)
	}
	events, err = domain.ValidateEvents(events)
	if err != nil {
		return nil, invalidProtobufRequest("%v", err)
	}
	if len(events) == 0 {
		return nil, invalidProtobufRequest("events is required")
	}
	if err := s.services.AppendEvents(ctx, request.GetStudyId(), events); err != nil {
		return nil, protobufServiceError(err)
	}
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
	events, err := s.services.QueryEvents(ctx, request.GetStudyId(), filter)
	if err != nil {
		return nil, protobufServiceError(err)
	}
	out := make([]*protocolv1.Event, 0, len(events))
	for _, event := range events {
		out = append(out, eventToProto(event))
	}
	s.services.Audit("query_events", request.GetStudyId(), map[string]interface{}{
		"protocol": "tcp", "database_id": s.databaseID, "remote_addr": conn.RemoteAddr().String(), "count": len(out),
	})
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_ReadEventsResponse{
		ReadEventsResponse: &protocolv1.ReadEventsResponse{Events: out},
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
	response.ReferencedSstableCount = nonNegativeUint64(numberFromMap(storage, "referenced_sstables"))
	response.ReferencedSstableBytes = nonNegativeUint64(numberFromMap(storage, "referenced_bytes"))

	memtables := s.services.MemTableStats()
	sizes := stringInt64Map(memtables["sizes"])
	records := stringInt64Map(memtables["records"])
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

func stringInt64Map(value any) map[string]int64 {
	switch values := value.(type) {
	case map[string]int64:
		return values
	case map[string]interface{}:
		out := make(map[string]int64, len(values))
		for key := range values {
			out[key] = numberFromMap(values, key)
		}
		return out
	default:
		return map[string]int64{}
	}
}

func nonNegativeUint64(value int64) uint64 {
	if value < 0 {
		return 0
	}
	return uint64(value)
}

func numberFromMap(values map[string]interface{}, key string) int64 {
	switch value := values[key].(type) {
	case int:
		return int64(value)
	case int32:
		return int64(value)
	case int64:
		return value
	case uint:
		if uint64(value) <= math.MaxInt64 {
			return int64(value)
		}
	case uint32:
		return int64(value)
	case uint64:
		if value <= math.MaxInt64 {
			return int64(value)
		}
	case float64:
		if value >= 0 && value <= math.MaxInt64 {
			return int64(value)
		}
	}
	return 0
}
