package tcp

import (
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/db"
)

var tcpLogger = common.NewDefaultLogger("tcp")

// Server is a TCP server for high-throughput EEG data ingestion.
type Server struct {
	database   *db.DB
	listener   net.Listener
	logger     *common.Logger
	stopCh     chan struct{}
	wg         sync.WaitGroup
	connCount  int64
	connMu     sync.RWMutex
	writeCount uint64
	writeMu    sync.RWMutex
}

// NewServer creates a new TCP server.
func NewServer(database *db.DB, port int) *Server {
	return &Server{
		database: database,
		logger:   common.NewDefaultLogger("tcp"),
		stopCh:   make(chan struct{}),
	}
}

// Start starts the TCP server (blocking).
func (s *Server) Start(port int) error {
	addr := fmt.Sprintf(":%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	s.listener = ln

	s.logger.Infof("TCP server listening on %s", addr)

	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-s.stopCh:
				return nil
			default:
				s.logger.Warnf("accept error: %v", err)
				continue
			}
		}

		s.wg.Add(1)
		s.connMu.Lock()
		s.connCount++
		s.connMu.Unlock()

		go func(c net.Conn) {
			defer s.wg.Done()
			defer func() {
				s.connMu.Lock()
				s.connCount--
				s.connMu.Unlock()
				c.Close()
			}()

			s.handleConnection(c)
		}(conn)
	}
}

// Stop gracefully shuts down the server.
func (s *Server) Stop() error {
	close(s.stopCh)
	if s.listener != nil {
		s.listener.Close()
	}
	s.wg.Wait()
	s.logger.Info("TCP server stopped")
	return nil
}

// Stats returns server statistics.
func (s *Server) Stats() map[string]interface{} {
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

func (s *Server) handleConnection(conn net.Conn) {
	remoteAddr := conn.RemoteAddr().String()
	s.logger.Debugf("new TCP connection from %s", remoteAddr)

	// Set read timeout for initial handshake
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	// Expect handshake
	frame, err := ReadFrame(conn)
	if err != nil {
		s.logger.Warnf("handshake read failed from %s: %v", remoteAddr, err)
		return
	}

	if frame.MsgType != MsgHandshakeReq {
		s.logger.Warnf("expected handshake from %s, got %02x", remoteAddr, frame.MsgType)
		WriteFrame(conn, MsgError, EncodeError(0x01, "expected handshake"))
		return
	}

	version, clientName, err := DecodeHandshakeReq(frame.Payload)
	if err != nil {
		s.logger.Warnf("handshake decode failed from %s: %v", remoteAddr, err)
		WriteFrame(conn, MsgError, EncodeError(0x02, "invalid handshake"))
		return
	}

	s.logger.Infof("handshake from %s: client=%s version=%d", remoteAddr, clientName, version)

	// Check protocol version
	if version != ProtocolVersion {
		s.logger.Warnf("version mismatch from %s: client=%d server=%d", remoteAddr, version, ProtocolVersion)
		WriteFrame(conn, MsgHandshakeResp, EncodeHandshakeResp(HandshakeVersionMismatch, "eegdb-1.0"))
		return
	}

	// Send handshake response
	if err := WriteFrame(conn, MsgHandshakeResp, EncodeHandshakeResp(HandshakeOK, "eegdb-1.0")); err != nil {
		s.logger.Warnf("handshake response failed to %s: %v", remoteAddr, err)
		return
	}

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
				s.logger.Debugf("connection closed by %s", remoteAddr)
			} else {
				s.logger.Warnf("read error from %s: %v", remoteAddr, err)
			}
			return
		}

		switch frame.MsgType {
		case MsgWriteSample:
			s.handleWriteSample(conn, frame.Payload)
		case MsgWriteBatch:
			s.handleWriteBatch(conn, frame.Payload)
		case MsgHeartbeatReq:
			if err := WriteFrame(conn, MsgHeartbeatResp, nil); err != nil {
				s.logger.Warnf("heartbeat response failed to %s: %v", remoteAddr, err)
				return
			}
		case MsgClose:
			s.logger.Debugf("close received from %s", remoteAddr)
			return
		default:
			s.logger.Warnf("unknown message type %02x from %s", frame.MsgType, remoteAddr)
			WriteFrame(conn, MsgError, EncodeError(0x03, fmt.Sprintf("unknown msg type: %02x", frame.MsgType)))
		}
	}
}

func (s *Server) handleWriteSample(conn net.Conn, payload []byte) {
	studyID, channelID, timestamp, value, err := DecodeWriteSample(payload)
	if err != nil {
		s.logger.Warnf("decode write sample failed: %v", err)
		WriteFrame(conn, MsgError, EncodeError(0x10, "invalid write sample"))
		return
	}

	if timestamp == 0 {
		timestamp = time.Now().UnixMicro()
	}

	if err := s.database.WriteSample(studyID, channelID, timestamp, int16(value)); err != nil {
		s.logger.Warnf("write sample failed: %v", err)
		WriteFrame(conn, MsgError, EncodeError(0x11, err.Error()))
		return
	}

	s.writeMu.Lock()
	s.writeCount++
	s.writeMu.Unlock()
}

func (s *Server) handleWriteBatch(conn net.Conn, payload []byte) {
	studyID, channelID, dataType, startTimestamp, sampleCount, sampleData, err := DecodeWriteBatch(payload)
	if err != nil {
		s.logger.Warnf("decode write batch failed: %v", err)
		WriteFrame(conn, MsgError, EncodeError(0x20, "invalid write batch"))
		return
	}

	if startTimestamp == 0 {
		startTimestamp = time.Now().UnixMicro()
	}

	// Get channel sample rate for interval calculation
	study, err := s.database.GetStudy(studyID)
	if err != nil {
		s.logger.Warnf("study not found: %s", studyID)
		WriteFrame(conn, MsgError, EncodeError(0x21, "study not found"))
		return
	}

	var sampleRate float64
	for _, ch := range study.Channels {
		if ch.ChannelID == channelID {
			sampleRate = ch.SampleRate
			break
		}
	}
	if sampleRate <= 0 {
		sampleRate = 512
	}
	intervalUs := int64(1e6 / sampleRate)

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
			arr[i] = float32(bits) // Simple cast for now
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
			arr[i] = float64(bits) // Simple cast for now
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

	written, err := s.database.WriteContinuousBatch(studyID, channelID, startTimestamp, intervalUs, dataType, data)
	if err != nil {
		s.logger.Warnf("write continuous batch failed: %v", err)
		WriteFrame(conn, MsgError, EncodeError(0x24, err.Error()))
		return
	}

	s.writeMu.Lock()
	s.writeCount += uint64(written)
	s.writeMu.Unlock()
}
