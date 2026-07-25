package tcpapi

import (
	"encoding/json"
	"net"

	"github.com/eegdb/eegdb/pkg/api/pb"
	"github.com/eegdb/eegdb/pkg/common"
)

type StudySummary struct {
	StudyID          string            `json:"study_id"`
	Name             string            `json:"name"`
	NumSamples       int64             `json:"num_samples"`
	NumChannels      int               `json:"num_channels"`
	CreatedAt        string            `json:"created_at"`
	Attributes       common.StudyAttrs `json:"attributes"`
	SourceFileFormat string            `json:"source_file_format,omitempty"`
}

type studyListResp struct {
	Studies []StudySummary `json:"studies"`
}

type tcpQueryEventsFilter struct {
	StartUS    int64   `json:"start_us"`
	EndUS      int64   `json:"end_us"`
	ChannelID  *uint16 `json:"channel_id"`
	CodePrefix string  `json:"code_prefix"`
	Type       string  `json:"type"`
	TrialID    string  `json:"trial_id"`
	Source     string  `json:"source"`
}

type tcpQueryChannelReq struct {
	StudyID    string   `json:"study_id"`
	ChannelID  uint16   `json:"channel_id"`
	StartUS    *int64   `json:"start_us,omitempty"`
	EndUS      *int64   `json:"end_us,omitempty"`
	IdxStart   *uint64  `json:"idx_start,omitempty"`
	IdxEnd     *uint64  `json:"idx_end,omitempty"`
	Physical   bool     `json:"physical,omitempty"`
	Downsample *int     `json:"downsample,omitempty"`
	Method     string   `json:"method,omitempty"`
	Reference  []uint16 `json:"reference,omitempty"`
}

func (s *TCPServer) handleStats(conn net.Conn) {
	dbJSON, err := json.Marshal(s.database.Stats())
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x77, "marshal stats failed"))
		return
	}
	tcpJSON, err := json.Marshal(s.Stats())
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x77, "marshal stats failed"))
		return
	}
	WriteFrame(conn, MsgStatsResp, pb.MarshalStatsResponse(&pb.StatsResponse{
		DbJSON:  dbJSON,
		TcpJSON: tcpJSON,
	}))
}

func (s *TCPServer) handleListStudies(conn net.Conn) {
	ids := s.database.ListStudies()
	summaries := make([]StudySummary, 0, len(ids))
	for _, id := range ids {
		study, err := s.database.GetStudy(id)
		if err != nil {
			s.logger.Warn("list studies get failed", "study_id", id, "err", err)
			continue
		}
		summaries = append(summaries, studyToSummary(study))
	}
	payload, err := json.Marshal(studyListResp{Studies: summaries})
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x60, "marshal list failed"))
		return
	}
	s.database.Audit("list_studies", "", map[string]interface{}{
		"protocol":    "tcp",
		"remote_addr": conn.RemoteAddr().String(),
		"count":       len(summaries),
	})
	WriteFrame(conn, MsgListStudiesResp, EncodeJSONPayload(payload))
}

func (s *TCPServer) handleGetStudy(conn net.Conn, payload []byte) {
	studyID, err := DecodeStudyIDReq(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x61, "invalid get study"))
		return
	}
	study, err := s.database.GetStudy(studyID)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x62, err.Error()))
		return
	}
	studyCopy := *study
	studyCopy.SSTableFiles = nil
	studyCopy.Events = nil
	payloadJSON, err := json.Marshal(&studyCopy)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x63, "marshal study failed"))
		return
	}
	s.database.Audit("get_study", studyID, map[string]interface{}{
		"protocol":    "tcp",
		"remote_addr": conn.RemoteAddr().String(),
	})
	WriteFrame(conn, MsgGetStudyResp, EncodeJSONPayload(payloadJSON))
}

func (s *TCPServer) handleSearchStudies(conn net.Conn, payload []byte) {
	attrsJSON, err := DecodeSearchStudiesReq(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x64, "invalid search request"))
		return
	}
	attrs := map[string]string{}
	if len(attrsJSON) > 0 {
		if err := json.Unmarshal(attrsJSON, &attrs); err != nil {
			WriteFrame(conn, MsgError, EncodeError(0x65, "invalid attrs json"))
			return
		}
	}
	studies, err := s.database.FindStudies(attrs)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x66, err.Error()))
		return
	}
	summaries := make([]StudySummary, 0, len(studies))
	for _, study := range studies {
		summaries = append(summaries, studyToSummary(study))
	}
	payloadOut, err := json.Marshal(studyListResp{Studies: summaries})
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x67, "marshal search failed"))
		return
	}
	s.database.Audit("search_studies", "", map[string]interface{}{
		"protocol":    "tcp",
		"remote_addr": conn.RemoteAddr().String(),
		"attrs":       attrs,
		"count":       len(summaries),
	})
	WriteFrame(conn, MsgSearchStudiesResp, EncodeJSONPayload(payloadOut))
}

func (s *TCPServer) handleDeleteStudy(conn net.Conn, payload []byte) {
	req, err := pb.UnmarshalDeleteStudyRequest(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x78, "invalid delete study"))
		return
	}
	studyID := req.GetStudyID()
	if err := s.database.DeleteStudyWithAuditDetail(studyID, map[string]interface{}{
		"protocol":    "tcp",
		"remote_addr": conn.RemoteAddr().String(),
	}); err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x79, err.Error()))
		return
	}
	WriteFrame(conn, MsgDeleteStudyResp, pb.MarshalDeleteStudyResponse(&pb.DeleteStudyResponse{
		Status:  "ok",
		StudyID: studyID,
	}))
}

func (s *TCPServer) handleUpdateStudy(conn net.Conn, payload []byte) {
	req, err := pb.UnmarshalUpdateStudyRequest(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x7C, "invalid update study"))
		return
	}
	if req.StudyID == "" {
		WriteFrame(conn, MsgError, EncodeError(0x7D, "study_id is required"))
		return
	}
	study, err := s.database.GetStudy(req.StudyID)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x7E, err.Error()))
		return
	}
	if req.HasName {
		study.Name = req.Name
	}
	if req.Attributes != nil {
		study.Attributes = studyAttrsFromMap(req.Attributes)
	}
	if len(req.ChannelsJSON) > 0 {
		var channels []common.ChannelDef
		if err := json.Unmarshal(req.ChannelsJSON, &channels); err != nil {
			WriteFrame(conn, MsgError, EncodeError(0x7C, "invalid update study channels"))
			return
		}
		study.Channels = channels
	}
	if err := s.database.UpdateStudy(study); err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x7F, err.Error()))
		return
	}
	studyCopy := *study
	studyCopy.SSTableFiles = nil
	studyCopy.Events = nil
	payloadJSON, err := json.Marshal(&studyCopy)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x80, "marshal update response failed"))
		return
	}
	WriteFrame(conn, MsgUpdateStudyResp, pb.MarshalUpdateStudyResponse(&pb.UpdateStudyResponse{
		StudyJSON: payloadJSON,
	}))
}

func studyToSummary(study *common.Study) StudySummary {
	return StudySummary{
		StudyID:          study.StudyID,
		Name:             study.Name,
		NumSamples:       study.NumSamples,
		NumChannels:      len(study.Channels),
		CreatedAt:        study.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
		Attributes:       study.Attributes,
		SourceFileFormat: study.SourceFileFormat,
	}
}

func studyAttrsFromMap(attrs map[string]string) common.StudyAttrs {
	out := common.StudyAttrs{}
	for key, value := range attrs {
		switch key {
		case "lab":
			out.Lab = value
		case "pi":
			out.PrincipalInvestigator = value
		case "device_type":
			out.DeviceType = value
		case "device_serial":
			out.DeviceSerial = value
		case "sampling_rate":
			out.SamplingRate = value
		case "paradigm":
			out.Paradigm = value
		case "population":
			out.Population = value
		case "condition":
			out.Condition = value
		case "session":
			out.Session = value
		case "ethics_approval":
			out.EthicsApproval = value
		default:
			if out.Custom == nil {
				out.Custom = map[string]string{}
			}
			out.Custom[key] = value
		}
	}
	return out
}
