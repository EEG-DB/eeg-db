package tcpapi

import (
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/api/pb"
	"github.com/eegdb/eegdb/pkg/common"
)

const maxReadBatchSamples = 65536

// StudySummary is a lightweight study listing entry for TCP clients.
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

func (s *TCPServer) handleReadBatch(conn net.Conn, payload []byte) {
	studyID, channelID, dataType, startIndex, sampleCount, err := DecodeReadBatchReq(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x68, "invalid read batch"))
		return
	}
	if sampleCount == 0 || sampleCount > maxReadBatchSamples {
		WriteFrame(conn, MsgError, EncodeError(0x69, fmt.Sprintf("sample count out of range: %d", sampleCount)))
		return
	}
	endIndex := startIndex + uint64(sampleCount)

	var resp []byte
	switch dataType {
	case common.DataTypeADC_RAW_INT16:
		samples, qerr := s.database.QueryChannelByIndex(studyID, channelID, startIndex, endIndex)
		if qerr != nil {
			WriteFrame(conn, MsgError, EncodeError(0x6A, qerr.Error()))
			return
		}
		resp, err = EncodeReadBatchResp(studyID, channelID, dataType, startIndex, samples)
	case common.DataTypeADC_RAW_INT24:
		samples, qerr := s.database.QueryChannelInt24ByIndex(studyID, channelID, startIndex, endIndex)
		if qerr != nil {
			WriteFrame(conn, MsgError, EncodeError(0x6A, qerr.Error()))
			return
		}
		resp, err = EncodeReadBatchResp(studyID, channelID, dataType, startIndex, samples)
	case common.DataTypeFLOAT32:
		samples, qerr := s.database.QueryChannelFloat32ByIndex(studyID, channelID, startIndex, endIndex)
		if qerr != nil {
			WriteFrame(conn, MsgError, EncodeError(0x6A, qerr.Error()))
			return
		}
		resp, err = EncodeReadBatchResp(studyID, channelID, dataType, startIndex, samples)
	case common.DataTypeFLOAT64:
		samples, qerr := s.database.QueryChannelFloat64ByIndex(studyID, channelID, startIndex, endIndex)
		if qerr != nil {
			WriteFrame(conn, MsgError, EncodeError(0x6A, qerr.Error()))
			return
		}
		resp, err = EncodeReadBatchResp(studyID, channelID, dataType, startIndex, samples)
	case common.DataTypeINT64:
		samples, qerr := s.database.QueryChannelInt64ByIndex(studyID, channelID, startIndex, endIndex)
		if qerr != nil {
			WriteFrame(conn, MsgError, EncodeError(0x6A, qerr.Error()))
			return
		}
		resp, err = EncodeReadBatchResp(studyID, channelID, dataType, startIndex, samples)
	default:
		WriteFrame(conn, MsgError, EncodeError(0x6B, fmt.Sprintf("unsupported data type: %d", dataType)))
		return
	}
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x6C, err.Error()))
		return
	}
	s.database.Audit("query_channel", studyID, map[string]interface{}{
		"protocol":     "tcp",
		"remote_addr":  conn.RemoteAddr().String(),
		"channel_id":   channelID,
		"idx_start":    startIndex,
		"idx_end":      endIndex,
		"sample_count": sampleCount,
		"data_type":    dataType,
		"mode":         "read_batch",
	})
	WriteFrame(conn, MsgReadBatchResp, resp)
}

func (s *TCPServer) handleReadCompressedBatch(conn net.Conn, payload []byte) {
	studyID, channelID, dataType, startIndex, sampleCount, codecID, err := DecodeReadCompressedBatchReq(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x71, "invalid compressed read batch"))
		return
	}
	if sampleCount == 0 || sampleCount > maxReadBatchSamples {
		WriteFrame(conn, MsgError, EncodeError(0x72, fmt.Sprintf("sample count out of range: %d", sampleCount)))
		return
	}
	codec := eegcodec.BlockCodec(codecID)
	if !eegcodec.ValidBlockCodec(codec) {
		WriteFrame(conn, MsgError, EncodeError(0x73, fmt.Sprintf("invalid codec: %d", codecID)))
		return
	}
	endIndex := startIndex + uint64(sampleCount)
	sampleRate := s.channelSampleRate(studyID, channelID)

	var compressed []byte
	var algo uint8
	switch dataType {
	case common.DataTypeADC_RAW_INT16:
		samples, qerr := s.database.QueryChannelByIndex(studyID, channelID, startIndex, endIndex)
		if qerr != nil {
			WriteFrame(conn, MsgError, EncodeError(0x74, qerr.Error()))
			return
		}
		compressed, algo, err = eegcodec.EncodeInt16SamplesWithCodec(samples, codec, sampleRate)
		sampleCount = uint32(len(samples))
	case common.DataTypeADC_RAW_INT24:
		samples, qerr := s.database.QueryChannelInt24ByIndex(studyID, channelID, startIndex, endIndex)
		if qerr != nil {
			WriteFrame(conn, MsgError, EncodeError(0x74, qerr.Error()))
			return
		}
		compressed, algo, err = eegcodec.EncodeInt32SamplesWithCodec(samples, codec, sampleRate)
		sampleCount = uint32(len(samples))
	case common.DataTypeFLOAT32:
		samples, qerr := s.database.QueryChannelFloat32ByIndex(studyID, channelID, startIndex, endIndex)
		if qerr != nil {
			WriteFrame(conn, MsgError, EncodeError(0x74, qerr.Error()))
			return
		}
		compressed, algo, err = eegcodec.EncodeFloat32SamplesWithCodec(samples, codec)
		sampleCount = uint32(len(samples))
	case common.DataTypeFLOAT64:
		samples, qerr := s.database.QueryChannelFloat64ByIndex(studyID, channelID, startIndex, endIndex)
		if qerr != nil {
			WriteFrame(conn, MsgError, EncodeError(0x74, qerr.Error()))
			return
		}
		compressed, algo, err = eegcodec.EncodeFloat64SamplesWithCodec(samples, codec)
		sampleCount = uint32(len(samples))
	case common.DataTypeINT64:
		samples, qerr := s.database.QueryChannelInt64ByIndex(studyID, channelID, startIndex, endIndex)
		if qerr != nil {
			WriteFrame(conn, MsgError, EncodeError(0x74, qerr.Error()))
			return
		}
		compressed, algo, err = eegcodec.EncodeInt64SamplesWithCodec(samples, codec)
		sampleCount = uint32(len(samples))
	default:
		WriteFrame(conn, MsgError, EncodeError(0x75, fmt.Sprintf("unsupported data type: %d", dataType)))
		return
	}
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x76, err.Error()))
		return
	}
	resp := EncodeReadCompressedBatchResp(studyID, channelID, dataType, startIndex, sampleCount, algo, compressed)
	s.database.Audit("query_channel", studyID, map[string]interface{}{
		"protocol":     "tcp",
		"remote_addr":  conn.RemoteAddr().String(),
		"channel_id":   channelID,
		"idx_start":    startIndex,
		"idx_end":      endIndex,
		"sample_count": sampleCount,
		"data_type":    dataType,
		"mode":         "read_compressed_batch",
		"codec":        codecID,
		"algo":         algo,
		"bytes":        len(compressed),
	})
	WriteFrame(conn, MsgReadCompressedBatchResp, resp)
}

func (s *TCPServer) handleQueryChannel(conn net.Conn, payload []byte) {
	wireReq, err := pb.UnmarshalQueryChannelRequest(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x82, "invalid query channel"))
		return
	}
	req := tcpQueryChannelReq{
		StudyID:   wireReq.GetStudyID(),
		ChannelID: uint16(wireReq.GetChannelID()),
		Physical:  wireReq.GetPhysical(),
		Method:    wireReq.GetMethod(),
	}
	if wireReq.GetHasStartUS() {
		v := wireReq.GetStartUS()
		req.StartUS = &v
	}
	if wireReq.GetHasEndUS() {
		v := wireReq.GetEndUS()
		req.EndUS = &v
	}
	if wireReq.GetHasIdxStart() {
		v := wireReq.GetIdxStart()
		req.IdxStart = &v
	}
	if wireReq.GetHasIdxEnd() {
		v := wireReq.GetIdxEnd()
		req.IdxEnd = &v
	}
	if wireReq.GetHasDownsample() {
		v := int(wireReq.GetDownsample())
		req.Downsample = &v
	}
	if refs := wireReq.GetReference(); len(refs) > 0 {
		req.Reference = make([]uint16, 0, len(refs))
		for _, ref := range refs {
			req.Reference = append(req.Reference, uint16(ref))
		}
	}
	if req.StudyID == "" {
		WriteFrame(conn, MsgError, EncodeError(0x83, "study_id is required"))
		return
	}

	useIndex := req.IdxStart != nil || req.IdxEnd != nil
	startIndex := uint64(0)
	endIndex := uint64(0)
	if req.IdxStart != nil {
		startIndex = *req.IdxStart
	}
	if req.IdxEnd != nil {
		endIndex = *req.IdxEnd
	}
	if useIndex && endIndex != 0 && endIndex < startIndex {
		WriteFrame(conn, MsgError, EncodeError(0x84, "idx_end must be >= idx_start"))
		return
	}

	if req.Downsample != nil {
		if len(req.Reference) > 0 {
			WriteFrame(conn, MsgError, EncodeError(0x85, "reference cannot be combined with downsample"))
			return
		}
		factor := *req.Downsample
		if factor < 1 {
			WriteFrame(conn, MsgError, EncodeError(0x86, "downsample must be >= 1"))
			return
		}
		if !useIndex {
			study, stErr := s.database.GetStudy(req.StudyID)
			if stErr != nil {
				WriteFrame(conn, MsgError, EncodeError(0x87, stErr.Error()))
				return
			}
			startIndex = study.StartIndex
			endIndex = study.EndIndex
			if endIndex == 0 {
				endIndex = ^uint64(0)
			}
		}
		method := req.Method
		if method == "" {
			method = "mean"
		}
		samples, effectiveRate, err := s.database.QueryChannelDownsample(req.StudyID, req.ChannelID, startIndex, endIndex, factor, method)
		if err != nil {
			WriteFrame(conn, MsgError, EncodeError(0x88, err.Error()))
			return
		}
		resp := &pb.QueryChannelResponse{
			StudyID:             req.StudyID,
			ChannelID:           uint32(req.ChannelID),
			SampleCount:         uint32(len(samples)),
			DataType:            "int16",
			DownsampleFactor:    uint32(factor),
			EffectiveSampleRate: effectiveRate,
			Int16Samples:        int16SliceToInt32(samples),
		}
		s.database.Audit("query_channel", req.StudyID, map[string]interface{}{
			"protocol":          "tcp",
			"remote_addr":       conn.RemoteAddr().String(),
			"channel_id":        req.ChannelID,
			"idx_start":         startIndex,
			"idx_end":           endIndex,
			"sample_count":      len(samples),
			"data_type":         "int16",
			"downsample_factor": factor,
			"method":            method,
		})
		WriteFrame(conn, MsgQueryChannelResp, pb.MarshalQueryChannelResponse(resp))
		return
	}

	dataType, err := s.database.GetChannelDataType(req.StudyID, req.ChannelID)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x8A, err.Error()))
		return
	}
	startUS := int64(0)
	endUS := int64(0)
	if req.StartUS != nil {
		startUS = *req.StartUS
	}
	if req.EndUS != nil {
		endUS = *req.EndUS
	}

	resp, err := s.queryChannelPB(req, dataType, useIndex, startIndex, endIndex, startUS, endUS)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x8B, err.Error()))
		return
	}
	s.database.Audit("query_channel", req.StudyID, map[string]interface{}{
		"protocol":    "tcp",
		"remote_addr": conn.RemoteAddr().String(),
		"channel_id":  req.ChannelID,
		"idx_start":   startIndex,
		"idx_end":     endIndex,
		"start_us":    startUS,
		"end_us":      endUS,
		"data_type":   dataType,
		"physical":    req.Physical,
		"references":  req.Reference,
		"bytes":       len(pb.MarshalQueryChannelResponse(resp)),
	})
	WriteFrame(conn, MsgQueryChannelResp, pb.MarshalQueryChannelResponse(resp))
}

func (s *TCPServer) handleReadEvents(conn net.Conn, payload []byte) {
	studyID, filterJSON, err := DecodeReadEventsReq(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x6D, "invalid read events"))
		return
	}
	filter := common.QueryEventsFilter{}
	if len(filterJSON) > 0 {
		var tf tcpQueryEventsFilter
		if err := json.Unmarshal(filterJSON, &tf); err != nil {
			WriteFrame(conn, MsgError, EncodeError(0x6E, "invalid events filter"))
			return
		}
		filter.StartUS = tf.StartUS
		filter.EndUS = tf.EndUS
		filter.ChannelID = tf.ChannelID
		filter.CodePrefix = tf.CodePrefix
		filter.Type = tf.Type
		filter.TrialID = tf.TrialID
		filter.Source = tf.Source
	}
	events, err := s.database.QueryEvents(studyID, filter)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x6F, err.Error()))
		return
	}
	resp, err := EncodeReadEventsResp(events)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x70, err.Error()))
		return
	}
	detail := map[string]interface{}{
		"protocol":    "tcp",
		"remote_addr": conn.RemoteAddr().String(),
		"count":       len(events),
		"start_us":    filter.StartUS,
		"end_us":      filter.EndUS,
		"code":        filter.CodePrefix,
		"type":        filter.Type,
		"trial_id":    filter.TrialID,
		"source":      filter.Source,
	}
	if filter.ChannelID != nil {
		detail["channel_id"] = *filter.ChannelID
	}
	s.database.Audit("query_events", studyID, detail)
	WriteFrame(conn, MsgReadEventsResp, resp)
}

func (s *TCPServer) handleReadEventsJSON(conn net.Conn, payload []byte) {
	studyID, filterJSON, err := DecodeReadEventsJSONReq(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x90, "invalid read events json"))
		return
	}
	filter := common.QueryEventsFilter{}
	if len(filterJSON) > 0 {
		var tf tcpQueryEventsFilter
		if err := json.Unmarshal(filterJSON, &tf); err != nil {
			WriteFrame(conn, MsgError, EncodeError(0x91, "invalid events filter"))
			return
		}
		filter.StartUS = tf.StartUS
		filter.EndUS = tf.EndUS
		filter.ChannelID = tf.ChannelID
		filter.CodePrefix = tf.CodePrefix
		filter.Type = tf.Type
		filter.TrialID = tf.TrialID
		filter.Source = tf.Source
	}
	events, err := s.database.QueryEvents(studyID, filter)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x92, err.Error()))
		return
	}
	resp, err := EncodeReadEventsJSONResp(events)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x93, err.Error()))
		return
	}
	s.database.Audit("query_events", studyID, map[string]interface{}{
		"protocol":    "tcp",
		"remote_addr": conn.RemoteAddr().String(),
		"count":       len(events),
		"start_us":    filter.StartUS,
		"end_us":      filter.EndUS,
		"code":        filter.CodePrefix,
		"type":        filter.Type,
		"trial_id":    filter.TrialID,
		"source":      filter.Source,
		"mode":        "json",
	})
	WriteFrame(conn, MsgReadEventsJSONResp, resp)
}

func (s *TCPServer) queryChannelPB(
	req tcpQueryChannelReq,
	dataType uint8,
	useIndex bool,
	startIndex uint64,
	endIndex uint64,
	startUS int64,
	endUS int64,
) (*pb.QueryChannelResponse, error) {
	if dataType == common.DataTypeADC_RAW_INT24 {
		if len(req.Reference) > 0 {
			return nil, fmt.Errorf("reference is only supported for int16 channels")
		}
		var samples []int32
		var err error
		if useIndex {
			samples, err = s.database.QueryChannelInt24ByIndex(req.StudyID, req.ChannelID, startIndex, endIndex)
		} else if startUS != 0 || endUS != 0 {
			samples, err = s.database.QueryChannelInt24Range(req.StudyID, req.ChannelID, startUS, endUS)
		} else {
			samples, err = s.database.QueryChannelInt24(req.StudyID, req.ChannelID)
		}
		if err != nil {
			return nil, err
		}
		return &pb.QueryChannelResponse{
			StudyID:      req.StudyID,
			ChannelID:    uint32(req.ChannelID),
			SampleCount:  uint32(len(samples)),
			DataType:     "int24",
			Int24Samples: samples,
		}, nil
	}

	if dataType == common.DataTypeFLOAT32 {
		if len(req.Reference) > 0 {
			return nil, fmt.Errorf("reference is only supported for int16 channels")
		}
		var samples []float32
		var err error
		if useIndex {
			samples, err = s.database.QueryChannelFloat32ByIndex(req.StudyID, req.ChannelID, startIndex, endIndex)
		} else if startUS != 0 || endUS != 0 {
			samples, err = s.database.QueryChannelFloat32Range(req.StudyID, req.ChannelID, startUS, endUS)
		} else {
			study, stErr := s.database.GetStudy(req.StudyID)
			if stErr != nil {
				return nil, stErr
			}
			end := study.EndIndex
			if end == 0 {
				end = ^uint64(0)
			}
			samples, err = s.database.QueryChannelFloat32ByIndex(req.StudyID, req.ChannelID, study.StartIndex, end)
		}
		if err != nil {
			return nil, err
		}
		return &pb.QueryChannelResponse{
			StudyID:        req.StudyID,
			ChannelID:      uint32(req.ChannelID),
			SampleCount:    uint32(len(samples)),
			DataType:       "float32",
			Float32Samples: samples,
		}, nil
	}

	if dataType == common.DataTypeFLOAT64 {
		if len(req.Reference) > 0 {
			return nil, fmt.Errorf("reference is only supported for int16 channels")
		}
		var samples []float64
		var err error
		if useIndex {
			samples, err = s.database.QueryChannelFloat64ByIndex(req.StudyID, req.ChannelID, startIndex, endIndex)
		} else if startUS != 0 || endUS != 0 {
			samples, err = s.database.QueryChannelFloat64Range(req.StudyID, req.ChannelID, startUS, endUS)
		} else {
			study, stErr := s.database.GetStudy(req.StudyID)
			if stErr != nil {
				return nil, stErr
			}
			end := study.EndIndex
			if end == 0 {
				end = ^uint64(0)
			}
			samples, err = s.database.QueryChannelFloat64ByIndex(req.StudyID, req.ChannelID, study.StartIndex, end)
		}
		if err != nil {
			return nil, err
		}
		return &pb.QueryChannelResponse{
			StudyID:        req.StudyID,
			ChannelID:      uint32(req.ChannelID),
			SampleCount:    uint32(len(samples)),
			DataType:       "float64",
			Float64Samples: samples,
		}, nil
	}

	if dataType == common.DataTypeINT64 {
		if len(req.Reference) > 0 {
			return nil, fmt.Errorf("reference is only supported for int16 channels")
		}
		var samples []int64
		var err error
		if useIndex {
			samples, err = s.database.QueryChannelInt64ByIndex(req.StudyID, req.ChannelID, startIndex, endIndex)
		} else if startUS != 0 || endUS != 0 {
			samples, err = s.database.QueryChannelInt64Range(req.StudyID, req.ChannelID, startUS, endUS)
		} else {
			study, stErr := s.database.GetStudy(req.StudyID)
			if stErr != nil {
				return nil, stErr
			}
			end := study.EndIndex
			if end == 0 {
				end = ^uint64(0)
			}
			samples, err = s.database.QueryChannelInt64ByIndex(req.StudyID, req.ChannelID, study.StartIndex, end)
		}
		if err != nil {
			return nil, err
		}
		return &pb.QueryChannelResponse{
			StudyID:      req.StudyID,
			ChannelID:    uint32(req.ChannelID),
			SampleCount:  uint32(len(samples)),
			DataType:     "int64",
			Int64Samples: samples,
		}, nil
	}

	if len(req.Reference) > 0 {
		var samples []float64
		var unit string
		var err error
		if useIndex {
			samples, unit, err = s.database.QueryChannelRereferenceByIndex(req.StudyID, req.ChannelID, req.Reference, startIndex, endIndex)
		} else if startUS != 0 || endUS != 0 {
			samples, unit, err = s.database.QueryChannelRereferenceRange(req.StudyID, req.ChannelID, req.Reference, startUS, endUS)
		} else {
			study, stErr := s.database.GetStudy(req.StudyID)
			if stErr != nil {
				return nil, stErr
			}
			end := study.EndIndex
			if end == 0 {
				end = ^uint64(0)
			}
			samples, unit, err = s.database.QueryChannelRereferenceByIndex(req.StudyID, req.ChannelID, req.Reference, study.StartIndex, end)
		}
		if err != nil {
			return nil, err
		}
		refs := make([]uint32, 0, len(req.Reference))
		for _, ref := range req.Reference {
			refs = append(refs, uint32(ref))
		}
		return &pb.QueryChannelResponse{
			StudyID:        req.StudyID,
			ChannelID:      uint32(req.ChannelID),
			SampleCount:    uint32(len(samples)),
			DataType:       "rereferenced",
			Unit:           unit,
			References:     refs,
			Float64Samples: samples,
		}, nil
	}

	var samples []int16
	var err error
	if useIndex {
		samples, err = s.database.QueryChannelByIndex(req.StudyID, req.ChannelID, startIndex, endIndex)
	} else if startUS != 0 || endUS != 0 {
		samples, err = s.database.QueryChannelRange(req.StudyID, req.ChannelID, startUS, endUS)
	} else {
		samples, err = s.database.QueryChannel(req.StudyID, req.ChannelID)
	}
	if err != nil {
		return nil, err
	}
	if req.Physical {
		study, stErr := s.database.GetStudy(req.StudyID)
		if stErr != nil {
			return nil, stErr
		}
		return tcpPhysicalPBResponse(study, req.ChannelID, samples, req.StudyID), nil
	}
	return &pb.QueryChannelResponse{
		StudyID:      req.StudyID,
		ChannelID:    uint32(req.ChannelID),
		SampleCount:  uint32(len(samples)),
		DataType:     "int16",
		Int16Samples: int16SliceToInt32(samples),
	}, nil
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

func (s *TCPServer) channelSampleRate(studyID string, channelID uint16) float64 {
	study, err := s.database.GetStudy(studyID)
	if err != nil {
		return 0
	}
	for _, ch := range study.Channels {
		if ch.ChannelID == channelID {
			return ch.SampleRate
		}
	}
	return 0
}

func tcpPhysicalPBResponse(study *common.Study, channelID uint16, samples []int16, studyID string) *pb.QueryChannelResponse {
	physMin, physMax := -500.0, 500.0
	unit := "uV"
	for _, ch := range study.Channels {
		if ch.ChannelID == channelID {
			physMin, physMax = ch.PhysicalMin, ch.PhysicalMax
			if ch.Unit != "" {
				unit = ch.Unit
			}
			break
		}
	}
	phys := common.Int16SamplesToPhysical(samples, physMin, physMax)
	return &pb.QueryChannelResponse{
		StudyID:        studyID,
		ChannelID:      uint32(channelID),
		SampleCount:    uint32(len(phys)),
		DataType:       "physical",
		Unit:           unit,
		Float64Samples: phys,
	}
}

func int16SliceToInt32(samples []int16) []int32 {
	out := make([]int32, 0, len(samples))
	for _, sample := range samples {
		out = append(out, int32(sample))
	}
	return out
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

func parseReferenceIDs(raw string) ([]uint16, error) {
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	ids := make([]uint16, 0, len(parts))
	seen := make(map[uint16]struct{}, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseUint(part, 10, 16)
		if err != nil {
			return nil, err
		}
		refID := uint16(id)
		if _, ok := seen[refID]; ok {
			continue
		}
		seen[refID] = struct{}{}
		ids = append(ids, refID)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return ids, nil
}
