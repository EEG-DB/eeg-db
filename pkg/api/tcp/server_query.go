package tcp

import (
	"encoding/json"
	"fmt"
	"net"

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
	WriteFrame(conn, MsgSearchStudiesResp, EncodeJSONPayload(payloadOut))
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
	WriteFrame(conn, MsgReadCompressedBatchResp, resp)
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
	WriteFrame(conn, MsgReadEventsResp, resp)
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
