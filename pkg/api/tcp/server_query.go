package tcp

import (
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb-codec/pkg/compress"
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
}

type tcpUpdateStudyReq struct {
	StudyID    string               `json:"study_id"`
	Name       *string              `json:"name,omitempty"`
	Attributes *common.StudyAttrs   `json:"attributes,omitempty"`
	Channels   *[]common.ChannelDef `json:"channels,omitempty"`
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

type tcpStudyActionResp struct {
	Status  string `json:"status"`
	StudyID string `json:"study_id"`
}

func (s *Server) handleStats(conn net.Conn) {
	payload, err := json.Marshal(map[string]interface{}{
		"db":  s.database.Stats(),
		"tcp": s.Stats(),
	})
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x77, "marshal stats failed"))
		return
	}
	WriteFrame(conn, MsgStatsResp, EncodeJSONPayload(payload))
}

func (s *Server) handleListStudies(conn net.Conn) {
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

func (s *Server) handleGetStudy(conn net.Conn, payload []byte) {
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

func (s *Server) handleSearchStudies(conn net.Conn, payload []byte) {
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

func (s *Server) handleDeleteStudy(conn net.Conn, payload []byte) {
	studyID, err := DecodeStudyIDReq(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x78, "invalid delete study"))
		return
	}
	if err := s.database.DeleteStudyWithAuditDetail(studyID, map[string]interface{}{
		"protocol":    "tcp",
		"remote_addr": conn.RemoteAddr().String(),
	}); err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x79, err.Error()))
		return
	}
	resp, err := json.Marshal(tcpStudyActionResp{Status: "ok", StudyID: studyID})
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x7A, "marshal delete response failed"))
		return
	}
	WriteFrame(conn, MsgDeleteStudyResp, EncodeJSONPayload(resp))
}

func (s *Server) handleUpdateStudy(conn net.Conn, payload []byte) {
	reqJSON, err := DecodeJSONPayload(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x7B, "invalid update study"))
		return
	}
	var req tcpUpdateStudyReq
	if err := json.Unmarshal(reqJSON, &req); err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x7C, "invalid update study json"))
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
	if req.Name != nil {
		study.Name = *req.Name
	}
	if req.Attributes != nil {
		study.Attributes = *req.Attributes
	}
	if req.Channels != nil {
		study.Channels = *req.Channels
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
	WriteFrame(conn, MsgUpdateStudyResp, EncodeJSONPayload(payloadJSON))
}

func (s *Server) handleReadBatch(conn net.Conn, payload []byte) {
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

func (s *Server) handleReadCompressedBatch(conn net.Conn, payload []byte) {
	studyID, channelID, dataType, startIndex, sampleCount, codecID, err := DecodeReadCompressedBatchReq(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x71, "invalid compressed read batch"))
		return
	}
	if sampleCount == 0 || sampleCount > maxReadBatchSamples {
		WriteFrame(conn, MsgError, EncodeError(0x72, fmt.Sprintf("sample count out of range: %d", sampleCount)))
		return
	}
	codec := compress.BlockCodec(codecID)
	if !compress.ValidBlockCodec(codec) {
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
		compressed, algo, err = compress.EncodeInt16SamplesWithCodec(samples, codec, sampleRate)
		sampleCount = uint32(len(samples))
	case common.DataTypeADC_RAW_INT24:
		samples, qerr := s.database.QueryChannelInt24ByIndex(studyID, channelID, startIndex, endIndex)
		if qerr != nil {
			WriteFrame(conn, MsgError, EncodeError(0x74, qerr.Error()))
			return
		}
		compressed, algo, err = compress.EncodeInt32SamplesWithCodec(samples, codec, sampleRate)
		sampleCount = uint32(len(samples))
	case common.DataTypeFLOAT32:
		samples, qerr := s.database.QueryChannelFloat32ByIndex(studyID, channelID, startIndex, endIndex)
		if qerr != nil {
			WriteFrame(conn, MsgError, EncodeError(0x74, qerr.Error()))
			return
		}
		compressed, algo, err = compress.EncodeFloat32SamplesWithCodec(samples, codec)
		sampleCount = uint32(len(samples))
	case common.DataTypeFLOAT64:
		samples, qerr := s.database.QueryChannelFloat64ByIndex(studyID, channelID, startIndex, endIndex)
		if qerr != nil {
			WriteFrame(conn, MsgError, EncodeError(0x74, qerr.Error()))
			return
		}
		compressed, algo, err = compress.EncodeFloat64SamplesWithCodec(samples, codec)
		sampleCount = uint32(len(samples))
	case common.DataTypeINT64:
		samples, qerr := s.database.QueryChannelInt64ByIndex(studyID, channelID, startIndex, endIndex)
		if qerr != nil {
			WriteFrame(conn, MsgError, EncodeError(0x74, qerr.Error()))
			return
		}
		compressed, algo, err = compress.EncodeInt64SamplesWithCodec(samples, codec)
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

func (s *Server) handleQueryChannel(conn net.Conn, payload []byte) {
	reqJSON, err := DecodeJSONPayload(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x81, "invalid query channel"))
		return
	}
	var req tcpQueryChannelReq
	if err := json.Unmarshal(reqJSON, &req); err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x82, "invalid query channel json"))
		return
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
		respJSON, err := json.Marshal(map[string]interface{}{
			"study_id":              req.StudyID,
			"channel_id":            req.ChannelID,
			"sample_count":          len(samples),
			"data_type":             "int16",
			"samples":               samples,
			"downsample_factor":     factor,
			"effective_sample_rate": effectiveRate,
		})
		if err != nil {
			WriteFrame(conn, MsgError, EncodeError(0x89, "marshal downsample response failed"))
			return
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
		WriteFrame(conn, MsgQueryChannelResp, EncodeJSONPayload(respJSON))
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

	respJSON, err := s.queryChannelJSON(req, dataType, useIndex, startIndex, endIndex, startUS, endUS)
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
		"bytes":       len(respJSON),
	})
	WriteFrame(conn, MsgQueryChannelResp, EncodeJSONPayload(respJSON))
}

func (s *Server) handleReadEvents(conn net.Conn, payload []byte) {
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
	}
	if filter.ChannelID != nil {
		detail["channel_id"] = *filter.ChannelID
	}
	s.database.Audit("query_events", studyID, detail)
	WriteFrame(conn, MsgReadEventsResp, resp)
}

func (s *Server) queryChannelJSON(
	req tcpQueryChannelReq,
	dataType uint8,
	useIndex bool,
	startIndex uint64,
	endIndex uint64,
	startUS int64,
	endUS int64,
) ([]byte, error) {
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
		return json.Marshal(map[string]interface{}{
			"study_id":     req.StudyID,
			"channel_id":   req.ChannelID,
			"sample_count": len(samples),
			"data_type":    "int24",
			"samples":      samples,
		})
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
		return json.Marshal(map[string]interface{}{
			"study_id":     req.StudyID,
			"channel_id":   req.ChannelID,
			"sample_count": len(samples),
			"data_type":    "float32",
			"samples":      samples,
		})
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
		return json.Marshal(map[string]interface{}{
			"study_id":     req.StudyID,
			"channel_id":   req.ChannelID,
			"sample_count": len(samples),
			"data_type":    "float64",
			"samples":      samples,
		})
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
		return json.Marshal(map[string]interface{}{
			"study_id":     req.StudyID,
			"channel_id":   req.ChannelID,
			"sample_count": len(samples),
			"data_type":    "int64",
			"samples":      samples,
		})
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
		return json.Marshal(map[string]interface{}{
			"study_id":     req.StudyID,
			"channel_id":   req.ChannelID,
			"sample_count": len(samples),
			"data_type":    "rereferenced",
			"unit":         unit,
			"references":   req.Reference,
			"samples":      samples,
		})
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
		return json.Marshal(tcpPhysicalResponse(study, req.ChannelID, samples, req.StudyID))
	}
	return json.Marshal(map[string]interface{}{
		"study_id":     req.StudyID,
		"channel_id":   req.ChannelID,
		"sample_count": len(samples),
		"data_type":    "int16",
		"samples":      samples,
	})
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

func (s *Server) channelSampleRate(studyID string, channelID uint16) float64 {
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

func tcpPhysicalResponse(study *common.Study, channelID uint16, samples []int16, studyID string) map[string]interface{} {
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
	return map[string]interface{}{
		"study_id":     studyID,
		"channel_id":   channelID,
		"sample_count": len(phys),
		"data_type":    "physical",
		"unit":         unit,
		"samples":      phys,
	}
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
