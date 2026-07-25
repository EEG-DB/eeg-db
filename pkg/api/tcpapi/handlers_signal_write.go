package tcpapi

import (
	"encoding/json"
	"fmt"
	"math"
	"net"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
)

func (s *TCPServer) handleWriteSample(conn net.Conn, payload []byte) {
	studyID, channelID, sampleIndex, value, err := DecodeWriteSample(payload)
	if err != nil {
		s.logger.Warn("decode write sample failed", "err", err)
		WriteFrame(conn, MsgError, EncodeError(0x10, "invalid write sample"))
		return
	}

	if err := s.database.WriteSample(studyID, channelID, sampleIndex, int16(value)); err != nil {
		s.logger.Warn("write sample failed", "err", err)
		WriteFrame(conn, MsgError, EncodeError(0x11, err.Error()))
		return
	}

	s.writeMu.Lock()
	s.writeCount++
	s.writeMu.Unlock()
}

func (s *TCPServer) handleWriteBatch(conn net.Conn, payload []byte) {
	studyID, channelID, dataType, startIndex, sampleCount, sampleData, err := DecodeWriteBatch(payload)
	if err != nil {
		s.logger.Warn("decode write batch failed", "err", err)
		WriteFrame(conn, MsgError, EncodeError(0x20, "invalid write batch"))
		return
	}

	defer common.StartTimer(s.logger, "write_batch", "sample_count", sampleCount)()

	// Convert sampleData to appropriate Go slice based on dataType
	var data interface{}
	switch dataType {
	case 0x01: // INT16
		if len(sampleData) != sampleCount*2 {
			WriteFrame(conn, MsgError, EncodeError(0x22, "int16 data size mismatch"))
			return
		}
		arr := make([]int16, sampleCount)
		for i := 0; i < sampleCount; i++ {
			arr[i] = int16(sampleData[i*2]) | int16(sampleData[i*2+1])<<8
		}
		data = arr
	case 0x02: // INT24
		if len(sampleData) != sampleCount*4 {
			WriteFrame(conn, MsgError, EncodeError(0x22, "int24 data size mismatch"))
			return
		}
		arr := make([]int32, sampleCount)
		for i := 0; i < sampleCount; i++ {
			arr[i] = int32(sampleData[i*4]) | int32(sampleData[i*4+1])<<8 | int32(sampleData[i*4+2])<<16 | int32(sampleData[i*4+3])<<24
		}
		data = arr
	case 0x03: // FLOAT32
		if len(sampleData) != sampleCount*4 {
			WriteFrame(conn, MsgError, EncodeError(0x22, "float32 data size mismatch"))
			return
		}
		arr := make([]float32, sampleCount)
		for i := 0; i < sampleCount; i++ {
			bits := uint32(sampleData[i*4]) | uint32(sampleData[i*4+1])<<8 | uint32(sampleData[i*4+2])<<16 | uint32(sampleData[i*4+3])<<24
			arr[i] = math.Float32frombits(bits)
		}
		data = arr
	case 0x04: // FLOAT64
		if len(sampleData) != sampleCount*8 {
			WriteFrame(conn, MsgError, EncodeError(0x22, "float64 data size mismatch"))
			return
		}
		arr := make([]float64, sampleCount)
		for i := 0; i < sampleCount; i++ {
			bits := uint64(sampleData[i*8]) | uint64(sampleData[i*8+1])<<8 | uint64(sampleData[i*8+2])<<16 | uint64(sampleData[i*8+3])<<24 |
				uint64(sampleData[i*8+4])<<32 | uint64(sampleData[i*8+5])<<40 | uint64(sampleData[i*8+6])<<48 | uint64(sampleData[i*8+7])<<56
			arr[i] = math.Float64frombits(bits)
		}
		data = arr
	case 0x05: // INT64
		if len(sampleData) != sampleCount*8 {
			WriteFrame(conn, MsgError, EncodeError(0x22, "int64 data size mismatch"))
			return
		}
		arr := make([]int64, sampleCount)
		for i := 0; i < sampleCount; i++ {
			arr[i] = int64(sampleData[i*8]) | int64(sampleData[i*8+1])<<8 | int64(sampleData[i*8+2])<<16 | int64(sampleData[i*8+3])<<24 |
				int64(sampleData[i*8+4])<<32 | int64(sampleData[i*8+5])<<40 | int64(sampleData[i*8+6])<<48 | int64(sampleData[i*8+7])<<56
		}
		data = arr
	default:
		WriteFrame(conn, MsgError, EncodeError(0x23, fmt.Sprintf("unsupported data type: %d", dataType)))
		return
	}

	written, err := s.database.WriteContinuousBatch(studyID, channelID, startIndex, dataType, data)
	if err != nil {
		s.logger.Warn("write continuous batch failed", "err", err)
		WriteFrame(conn, MsgError, EncodeError(0x24, err.Error()))
		return
	}

	s.writeMu.Lock()
	s.writeCount += uint64(written)
	s.writeMu.Unlock()
}

func (s *TCPServer) handleCreateStudy(conn net.Conn, payload []byte) {
	name, channelsJSON, attrsJSON, sourceFileJSON, err := DecodeCreateStudyWithSource(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x30, "invalid create study"))
		return
	}
	var channels []common.ChannelDef
	if err := json.Unmarshal(channelsJSON, &channels); err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x31, "invalid channels json"))
		return
	}
	var attrs common.StudyAttrs
	if len(attrsJSON) > 0 {
		if err := json.Unmarshal(attrsJSON, &attrs); err != nil {
			WriteFrame(conn, MsgError, EncodeError(0x34, "invalid attrs json"))
			return
		}
	}
	var sourceFile *common.SourceFileMetadata
	if len(sourceFileJSON) > 0 {
		var meta common.SourceFileMetadata
		if err := json.Unmarshal(sourceFileJSON, &meta); err != nil {
			WriteFrame(conn, MsgError, EncodeError(0x35, "invalid source_file json"))
			return
		}
		if meta.ImportedAt.IsZero() {
			meta.ImportedAt = time.Now().UTC()
		}
		if meta.SoftwareVersion == "" {
			meta.SoftwareVersion = common.EEGDBVersion
		}
		sourceFile = &meta
	}
	studyID, err := common.GenerateStudyID()
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x32, err.Error()))
		return
	}
	study := &common.Study{
		StudyID:    studyID,
		Name:       name,
		Channels:   channels,
		Attributes: attrs,
		SourceFile: sourceFile,
		CreatedAt:  time.Now().UTC(),
	}
	if err := s.database.CreateStudy(study); err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x33, err.Error()))
		return
	}
	resp := EncodeCreateStudyResp(studyID)
	WriteFrame(conn, MsgCreateStudy, resp)
}

func (s *TCPServer) handleWriteEvents(conn net.Conn, payload []byte) {
	studyID, eventData, err := DecodeWriteEvents(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x40, "invalid write events"))
		return
	}
	events, err := DecodeEventsList(eventData)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x41, err.Error()))
		return
	}
	if err := s.database.AppendEvents(studyID, events); err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x42, err.Error()))
		return
	}
}

func (s *TCPServer) handleWriteEventsJSON(conn net.Conn, payload []byte) {
	studyID, eventsJSON, err := DecodeWriteEventsJSON(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x43, "invalid write events json"))
		return
	}
	var req struct {
		Events []common.Event `json:"events"`
	}
	if err := json.Unmarshal(eventsJSON, &req); err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x44, "invalid events json"))
		return
	}
	if len(req.Events) == 0 {
		WriteFrame(conn, MsgError, EncodeError(0x45, "events is required"))
		return
	}
	if err := s.database.AppendEvents(studyID, req.Events); err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x46, err.Error()))
		return
	}
}

func (s *TCPServer) handleFlushStudy(conn net.Conn, payload []byte) {
	studyID, err := DecodeFlushStudy(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x50, "invalid flush study"))
		return
	}
	if err := s.database.FlushMemTable(studyID); err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x51, err.Error()))
		return
	}
}
