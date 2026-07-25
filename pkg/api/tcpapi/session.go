package tcpapi

import (
	"io"
	"net"
	"time"

	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/common"
)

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

		outcome, closeConnection := s.dispatchFrame(conn, frame, remoteAddr)
		s.logTCPRequest(connectionID, requestID, remoteAddr, clientName, messageName, frame, outcome, requestStarted)
		if closeConnection {
			return
		}
	}
}
