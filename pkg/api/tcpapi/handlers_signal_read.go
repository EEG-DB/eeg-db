package tcpapi

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/api/pb"
	"github.com/eegdb/eegdb/pkg/common"
)

const maxReadBatchSamples = 65536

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
