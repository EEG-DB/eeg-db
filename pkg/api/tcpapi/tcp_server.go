package tcpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/ipallow"
)

// TCPServerConfig configures the TCP server.
type TCPServerConfig struct {
	AllowedIPs       ipallow.List
	AccessLogEnabled bool
	AccessLogPath    string
}

// TCPServer is a TCP server for high-throughput EEG data ingestion.
type TCPServer struct {
	database     *db.DB
	allowed      ipallow.List
	listener     net.Listener
	listenerMu   sync.Mutex
	stopped      bool
	logger       *slog.Logger
	accessLogger *slog.Logger
	accessOutput io.Closer
	stopCh       chan struct{}
	wg           sync.WaitGroup
	connections  map[net.Conn]struct{}
	connCount    int64
	connMu       sync.RWMutex
	writeCount   uint64
	writeMu      sync.RWMutex
	accessLog    bool
}

// NewTCPServer creates a new TCP server.
func NewTCPServer(database *db.DB, cfg TCPServerConfig) *TCPServer {
	logger := common.L("tcp")
	accessLogger := common.L("tcp.access")
	var accessOutput io.Closer
	if cfg.AccessLogEnabled && cfg.AccessLogPath != "" {
		if err := os.MkdirAll(filepath.Dir(cfg.AccessLogPath), 0o755); err != nil {
			logger.Error("create access log directory failed", "path", cfg.AccessLogPath, "error", err)
		} else if output, err := os.OpenFile(cfg.AccessLogPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err != nil {
			logger.Error("open access log failed", "path", cfg.AccessLogPath, "error", err)
		} else {
			accessOutput = output
			accessLogger = common.NewLogger(common.LogConfig{
				Level:  common.Level(),
				Format: "text",
				Output: output,
			}).With("component", "tcp.access")
		}
	}
	return &TCPServer{
		database:     database,
		allowed:      cfg.AllowedIPs,
		logger:       logger,
		accessLogger: accessLogger,
		accessOutput: accessOutput,
		accessLog:    cfg.AccessLogEnabled,
		stopCh:       make(chan struct{}),
		connections:  make(map[net.Conn]struct{}),
	}
}

// Start starts the TCP server (blocking).
func (s *TCPServer) Start(port int) error {
	addr := fmt.Sprintf(":%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}

	s.listenerMu.Lock()
	if s.stopped {
		s.listenerMu.Unlock()
		ln.Close()
		return nil
	}
	s.listener = ln
	s.listenerMu.Unlock()

	s.logger.Info("TCP server listening", "addr", addr)

	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-s.stopCh:
				return nil
			default:
				s.logger.Warn("accept error", "err", err)
				continue
			}
		}

		if !s.allowed.HostAllowed(conn.RemoteAddr().String()) {
			s.logger.Warn("connection rejected by IP allowlist", "remote", conn.RemoteAddr())
			conn.Close()
			continue
		}

		s.listenerMu.Lock()
		if s.stopped {
			s.listenerMu.Unlock()
			conn.Close()
			return nil
		}
		s.wg.Add(1)
		s.connMu.Lock()
		s.connections[conn] = struct{}{}
		s.connCount++
		s.connMu.Unlock()
		s.listenerMu.Unlock()

		go func(c net.Conn) {
			defer s.wg.Done()
			defer func() {
				s.connMu.Lock()
				delete(s.connections, c)
				s.connCount--
				s.connMu.Unlock()
				c.Close()
			}()

			s.handleConnection(c)
		}(conn)
	}
}

// Stop gracefully shuts down the server.
func (s *TCPServer) Stop() error {
	s.listenerMu.Lock()
	if !s.stopped {
		s.stopped = true
		close(s.stopCh)
	}
	if s.listener != nil {
		s.listener.Close()
	}
	s.listenerMu.Unlock()

	s.connMu.Lock()
	for conn := range s.connections {
		conn.Close()
	}
	s.connMu.Unlock()

	s.wg.Wait()
	if s.accessOutput != nil {
		output := s.accessOutput
		s.accessOutput = nil
		if err := output.Close(); err != nil {
			return err
		}
	}
	s.logger.Info("TCP server stopped")
	return nil
}

// Stats returns server statistics.
func (s *TCPServer) Stats() map[string]interface{} {
	s.connMu.RLock()
	conns := s.connCount
	s.connMu.RUnlock()

	s.writeMu.RLock()
	writes := s.writeCount
	s.writeMu.RUnlock()

	return map[string]interface{}{
		"active_connections": conns,
		"total_writes":       writes,
	}
}

func (s *TCPServer) handleConnection(conn net.Conn) {
	remoteAddr := conn.RemoteAddr().String()
	connectionID := common.NewTraceID()
	connectionStarted := time.Now()
	s.logger.Info("tcp connection opened",
		"connection_id", connectionID,
		"remote", remoteAddr)
	defer func() {
		s.logger.Info("tcp connection closed",
			"connection_id", connectionID,
			"remote", remoteAddr,
			"duration_ms", time.Since(connectionStarted).Milliseconds())
	}()

	// Set read timeout for initial handshake
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	// Expect handshake
	frame, err := ReadFrame(conn)
	if err != nil {
		s.logger.Warn("handshake read failed", "remote", remoteAddr, "err", err)
		return
	}

	if frame.MsgType != MsgHandshakeReq {
		s.logger.Warn("expected handshake", "remote", remoteAddr, "msg_type", frame.MsgType)
		WriteFrame(conn, MsgError, EncodeError(0x01, "expected handshake"))
		return
	}

	version, clientName, err := DecodeHandshakeReq(frame.Payload)
	if err != nil {
		s.logger.Warn("handshake decode failed", "remote", remoteAddr, "err", err)
		WriteFrame(conn, MsgError, EncodeError(0x02, "invalid handshake"))
		return
	}

	// Check protocol version (v1 upload-only clients remain compatible).
	if version < ProtocolVersionMin || version > ProtocolVersion {
		s.logger.Warn("version mismatch",
			"remote", remoteAddr,
			"client_version", version,
			"server_version", ProtocolVersion)
		WriteFrame(conn, MsgHandshakeResp, EncodeHandshakeResp(HandshakeVersionMismatch, "eegdb-1.0", nil))
		return
	}

	authSvc := s.database.Auth()
	var tcpNonce []byte
	role := auth.RoleAdmin
	if authSvc != nil && authSvc.Enabled() {
		var err error
		tcpNonce, err = auth.NewSessionNonce()
		if err != nil {
			s.logger.Warn("nonce generation failed", "remote", remoteAddr, "err", err)
			return
		}
	}

	if err := WriteFrame(conn, MsgHandshakeResp, EncodeHandshakeResp(HandshakeOK, "eegdb-1.0", tcpNonce)); err != nil {
		s.logger.Warn("handshake response failed", "remote", remoteAddr, "err", err)
		return
	}

	if authSvc != nil && authSvc.Enabled() {
		authFrame, err := ReadFrame(conn)
		if err != nil {
			s.logger.Warn("auth proof read failed", "remote", remoteAddr, "err", err)
			return
		}
		if authFrame.MsgType != MsgAuthProof {
			WriteFrame(conn, MsgAuthResp, EncodeAuthResp(1))
			return
		}
		tokenName, proof, err := DecodeAuthProof(authFrame.Payload)
		if err != nil {
			WriteFrame(conn, MsgAuthResp, EncodeAuthResp(1))
			return
		}
		rec, err := authSvc.ValidateTCPProof(tokenName, tcpNonce, proof)
		if err != nil {
			s.logger.Warn("tcp auth failed", "remote", remoteAddr, "client", clientName, "token_name", tokenName, "err", err)
			WriteFrame(conn, MsgAuthResp, EncodeAuthResp(1))
			return
		}
		role = rec.Role
		if err := WriteFrame(conn, MsgAuthResp, EncodeAuthResp(0)); err != nil {
			return
		}
	}

	s.logger.Info("handshake complete",
		"connection_id", connectionID,
		"remote", remoteAddr,
		"client", clientName,
		"version", version)

	// Clear read deadline after successful handshake
	conn.SetReadDeadline(time.Time{})

	// Main message loop
	for {
		select {
		case <-s.stopCh:
			WriteFrame(conn, MsgClose, nil)
			return
		default:
		}

		frame, err := ReadFrame(conn)
		if err != nil {
			if err == io.EOF {
				s.logger.Debug("connection closed by client", "remote", remoteAddr)
			} else {
				s.logger.Warn("read error", "remote", remoteAddr, "err", err)
			}
			return
		}

		requestStarted := time.Now()
		requestID := common.NewTraceID()
		messageName := tcpMessageName(frame.MsgType)

		if !allowsTCPMessage(role, frame.MsgType) {
			s.logger.Warn("tcp forbidden", "remote", remoteAddr, "client", clientName, "role", role, "msg_type", frame.MsgType)
			WriteFrame(conn, MsgError, EncodeError(0x04, "forbidden"))
			s.logTCPRequest(connectionID, requestID, remoteAddr, clientName, messageName, frame, "forbidden", requestStarted)
			continue
		}

		outcome := "handled"
		switch frame.MsgType {
		case MsgWriteSample:
			s.handleWriteSample(conn, frame.Payload)
		case MsgWriteBatch:
			s.handleWriteBatch(conn, frame.Payload)
		case MsgCreateStudy:
			s.handleCreateStudy(conn, frame.Payload)
		case MsgWriteEvents:
			s.handleWriteEvents(conn, frame.Payload)
		case MsgWriteEventsJSON:
			s.handleWriteEventsJSON(conn, frame.Payload)
		case MsgFlushStudy:
			s.handleFlushStudy(conn, frame.Payload)
		case MsgHeartbeatReq:
			if err := WriteFrame(conn, MsgHeartbeatResp, nil); err != nil {
				s.logger.Warn("heartbeat response failed", "remote", remoteAddr, "err", err)
				s.logTCPRequest(connectionID, requestID, remoteAddr, clientName, messageName, frame, "write_error", requestStarted)
				return
			}
		case MsgStatsReq:
			s.handleStats(conn)
		case MsgListStudiesReq:
			s.handleListStudies(conn)
		case MsgGetStudyReq:
			s.handleGetStudy(conn, frame.Payload)
		case MsgSearchStudiesReq:
			s.handleSearchStudies(conn, frame.Payload)
		case MsgDeleteStudyReq:
			s.handleDeleteStudy(conn, frame.Payload)
		case MsgUpdateStudyReq:
			s.handleUpdateStudy(conn, frame.Payload)
		case MsgReadBatchReq:
			s.handleReadBatch(conn, frame.Payload)
		case MsgReadCompressedBatchReq:
			s.handleReadCompressedBatch(conn, frame.Payload)
		case MsgReadEventsReq:
			s.handleReadEvents(conn, frame.Payload)
		case MsgReadEventsJSONReq:
			s.handleReadEventsJSON(conn, frame.Payload)
		case MsgQueryChannelReq:
			s.handleQueryChannel(conn, frame.Payload)
		case MsgClose:
			s.logger.Debug("close received", "remote", remoteAddr)
			s.logTCPRequest(connectionID, requestID, remoteAddr, clientName, messageName, frame, "closed", requestStarted)
			return
		default:
			outcome = "unknown"
			s.logger.Warn("unknown message type", "remote", remoteAddr, "msg_type", frame.MsgType)
			WriteFrame(conn, MsgError, EncodeError(0x03, fmt.Sprintf("unknown msg type: %02x", frame.MsgType)))
		}
		s.logTCPRequest(connectionID, requestID, remoteAddr, clientName, messageName, frame, outcome, requestStarted)
	}
}

func (s *TCPServer) logTCPRequest(connectionID, requestID, remote, client, messageName string, frame *Frame, outcome string, started time.Time) {
	elapsed := time.Since(started)
	operation := "tcp_" + messageName
	common.ObserveOperation(operation, elapsed)
	baseArgs := []any{
		"protocol", "tcp",
		"connection_id", connectionID,
		"request_id", requestID,
		"remote", remote,
		"client", client,
		"message", messageName,
		"msg_type", fmt.Sprintf("0x%02x", frame.MsgType),
		"payload_bytes", len(frame.Payload),
		"outcome", outcome,
		"duration_ms", elapsed.Milliseconds(),
	}
	if s.accessLog {
		accessArgs := append([]any{"category", "access"}, baseArgs...)
		s.accessLogger.Info("tcp access", accessArgs...)
	}
	if common.PerfEnabled() && elapsed >= common.SlowThreshold() {
		perfArgs := append([]any{"category", "perf"}, baseArgs...)
		perfArgs = append(perfArgs, "slow", true, "op_name", operation)
		s.logger.Warn("slow tcp request", perfArgs...)
	}
}

func tcpMessageName(msgType uint8) string {
	switch msgType {
	case MsgHandshakeReq:
		return "handshake"
	case MsgAuthProof:
		return "auth"
	case MsgWriteSample:
		return "write_sample"
	case MsgWriteBatch:
		return "write_batch"
	case MsgCreateStudy:
		return "create_study"
	case MsgWriteEvents:
		return "write_events"
	case MsgWriteEventsJSON:
		return "write_events_json"
	case MsgFlushStudy:
		return "flush_study"
	case MsgHeartbeatReq:
		return "heartbeat"
	case MsgStatsReq:
		return "stats"
	case MsgListStudiesReq:
		return "list_studies"
	case MsgGetStudyReq:
		return "get_study"
	case MsgSearchStudiesReq:
		return "search_studies"
	case MsgDeleteStudyReq:
		return "delete_study"
	case MsgUpdateStudyReq:
		return "update_study"
	case MsgReadBatchReq:
		return "read_batch"
	case MsgReadCompressedBatchReq:
		return "read_compressed_batch"
	case MsgReadEventsReq:
		return "read_events"
	case MsgReadEventsJSONReq:
		return "read_events_json"
	case MsgQueryChannelReq:
		return "query_channel"
	case MsgClose:
		return "close"
	default:
		return "unknown"
	}
}

func allowsTCPMessage(role auth.Role, msgType uint8) bool {
	if role == auth.RoleAdmin {
		return true
	}
	switch msgType {
	case MsgHeartbeatReq, MsgStatsReq, MsgListStudiesReq, MsgGetStudyReq, MsgSearchStudiesReq, MsgReadBatchReq, MsgReadCompressedBatchReq, MsgReadEventsReq, MsgReadEventsJSONReq, MsgQueryChannelReq, MsgClose:
		return role == auth.RoleRead || role == auth.RoleWrite
	case MsgWriteSample, MsgWriteBatch, MsgCreateStudy, MsgWriteEvents, MsgWriteEventsJSON, MsgFlushStudy, MsgDeleteStudyReq, MsgUpdateStudyReq:
		return role == auth.RoleWrite
	default:
		return false
	}
}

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
