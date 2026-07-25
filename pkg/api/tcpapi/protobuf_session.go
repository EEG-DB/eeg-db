package tcpapi

import (
	"errors"
	"io"
	"net"
	"time"

	protocolv1 "github.com/eegdb/eegdb/internal/gen/eegdb/v1"
	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/common"
	"google.golang.org/protobuf/proto"
)

const protobufHandshakeTimeout = 5 * time.Second

func (s *TCPServer) handleProtobufConnection(conn net.Conn) {
	remoteAddr := conn.RemoteAddr().String()
	connectionID := common.NewTraceID()
	started := time.Now()
	reader := NewProtobufFrameReader(conn)
	s.logger.Info("tcp connection opened", "connection_id", connectionID, "remote", remoteAddr)
	defer func() {
		s.logger.Info("tcp connection closed",
			"connection_id", connectionID,
			"remote", remoteAddr,
			"duration_ms", time.Since(started).Milliseconds())
	}()

	_ = conn.SetReadDeadline(time.Now().Add(protobufHandshakeTimeout))
	handshakeEnvelope, err := reader.ReadEnvelope()
	if err != nil {
		s.logger.Warn("protobuf handshake read failed", "remote", remoteAddr, "err", err)
		return
	}
	handshake := handshakeEnvelope.GetHandshakeRequest()
	if handshake == nil {
		_ = writeProtobufError(conn, handshakeEnvelope.GetRequestId(), protocolv1.ErrorCode_ERROR_CODE_INVALID_REQUEST, "expected handshake request", false)
		return
	}

	authService := s.database.Auth()
	authRequired := authService != nil && authService.Enabled()
	role := auth.RoleAdmin
	var nonce []byte
	if authRequired {
		nonce, err = auth.NewSessionNonce()
		if err != nil {
			s.logger.Warn("nonce generation failed", "remote", remoteAddr, "err", err)
			return
		}
	}
	if err := WriteProtobufEnvelope(conn, protobufResponse(handshakeEnvelope.GetRequestId(), &protocolv1.Envelope{
		Body: &protocolv1.Envelope_HandshakeResponse{HandshakeResponse: &protocolv1.HandshakeResponse{
			ServerVersion: common.EEGDBVersion,
			AuthRequired:  authRequired,
			Nonce:         nonce,
		}},
	})); err != nil {
		return
	}

	if authRequired {
		authEnvelope, readErr := reader.ReadEnvelope()
		if readErr != nil {
			s.logger.Warn("protobuf auth read failed", "remote", remoteAddr, "err", readErr)
			return
		}
		authRequest := authEnvelope.GetAuthRequest()
		if authRequest == nil {
			_ = writeProtobufError(conn, authEnvelope.GetRequestId(), protocolv1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, "expected auth request", false)
			return
		}
		record, authErr := authService.ValidateTCPProof(authRequest.GetTokenName(), nonce, authRequest.GetProof())
		if authErr != nil {
			s.logger.Warn("tcp auth failed", "remote", remoteAddr, "client", handshake.GetClientName(), "token_name", authRequest.GetTokenName(), "err", authErr)
			_ = WriteProtobufEnvelope(conn, protobufResponse(authEnvelope.GetRequestId(), &protocolv1.Envelope{
				Body: &protocolv1.Envelope_AuthResponse{AuthResponse: &protocolv1.AuthResponse{Authenticated: false}},
			}))
			return
		}
		role = record.Role
		if err := WriteProtobufEnvelope(conn, protobufResponse(authEnvelope.GetRequestId(), &protocolv1.Envelope{
			Body: &protocolv1.Envelope_AuthResponse{AuthResponse: &protocolv1.AuthResponse{
				Authenticated: true,
				Role:          string(role),
			}},
		})); err != nil {
			return
		}
	}

	_ = conn.SetReadDeadline(time.Time{})
	s.logger.Info("handshake complete",
		"connection_id", connectionID,
		"remote", remoteAddr,
		"client", handshake.GetClientName(),
		"version", ProtobufProtocolVersion)

	for {
		select {
		case <-s.stopCh:
			return
		default:
		}

		envelope, readErr := reader.ReadEnvelope()
		if readErr != nil {
			if IsRecoverableFrameError(readErr) {
				s.logger.Warn("recoverable protobuf frame error", "remote", remoteAddr, "err", readErr)
				_ = writeProtobufError(conn, 0, protocolv1.ErrorCode_ERROR_CODE_INVALID_FRAME, readErr.Error(), true)
				continue
			}
			if !errors.Is(readErr, io.EOF) {
				s.logger.Warn("protobuf read error", "remote", remoteAddr, "err", readErr)
			}
			return
		}

		requestStarted := time.Now()
		messageName := protobufMessageName(envelope)
		if !allowsProtobufMessage(role, envelope) {
			_ = writeProtobufError(conn, envelope.GetRequestId(), protocolv1.ErrorCode_ERROR_CODE_FORBIDDEN, "forbidden", false)
			s.logProtobufRequest(connectionID, envelope.GetRequestId(), remoteAddr, handshake.GetClientName(), messageName, proto.Size(envelope), "forbidden", requestStarted)
			continue
		}

		response, closeConnection := s.dispatchProtobufEnvelope(conn, envelope)
		outcome := "handled"
		if response != nil {
			if err := WriteProtobufEnvelope(conn, response); err != nil {
				s.logger.Warn("protobuf response failed", "remote", remoteAddr, "err", err)
				outcome = "write_error"
				closeConnection = true
			} else if response.GetErrorResponse() != nil {
				outcome = "error"
			}
		}
		s.logProtobufRequest(connectionID, envelope.GetRequestId(), remoteAddr, handshake.GetClientName(), messageName, proto.Size(envelope), outcome, requestStarted)
		if closeConnection {
			return
		}
	}
}

func protobufResponse(requestID uint64, envelope *protocolv1.Envelope) *protocolv1.Envelope {
	envelope.ProtocolVersion = ProtobufProtocolVersion
	envelope.RequestId = requestID
	return envelope
}
