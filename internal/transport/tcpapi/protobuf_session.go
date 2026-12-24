package tcpapi

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"strings"
	"time"

	"github.com/EEG-DB/eeg-db/internal/application"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	"github.com/EEG-DB/eeg-db/pkg/logging"
	protocolv1 "github.com/EEG-DB/eeg-db/proto/gen/go/eegdb/v1"
	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"google.golang.org/protobuf/proto"
)

const protobufHandshakeTimeout = 5 * time.Second

func (s *TCPServer) handleProtobufConnection(ctx context.Context, conn net.Conn) {
	remoteAddr := conn.RemoteAddr().String()
	connectionID := logging.NewTraceID()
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
		_ = s.writeProtobufError(conn, handshakeEnvelope.GetRequestId(), handshakeEnvelope.GetDatabaseId(), protocolv1.ErrorCode_ERROR_CODE_INVALID_REQUEST, "expected handshake request", false)
		return
	}
	databaseID := strings.TrimSpace(handshakeEnvelope.GetDatabaseId())
	catalog := handshake.GetCatalogOnly()
	var authService application.AccessTokenValidator
	if catalog {
		if databaseID != "" {
			_ = s.writeProtobufError(conn, handshakeEnvelope.RequestId, databaseID, protocolv1.ErrorCode_ERROR_CODE_INVALID_REQUEST, "catalog requests must omit database_id", false)
			return
		}
		lease, e := s.serviceResolver.AcquireProcess()
		if e != nil {
			_ = s.writeProtobufError(conn, handshakeEnvelope.RequestId, "", protocolv1.ErrorCode_ERROR_CODE_INTERNAL, "account service unavailable", true)
			return
		}
		defer lease.Release()
		authService = lease.Services.AuthService
		if authService == nil {
			_ = s.writeProtobufError(conn, handshakeEnvelope.RequestId, "", protocolv1.ErrorCode_ERROR_CODE_INTERNAL, "account service unavailable", true)
			return
		}
	} else {
		if databaseID == "" {
			_ = s.writeProtobufError(conn, handshakeEnvelope.GetRequestId(), "", protocolv1.ErrorCode_ERROR_CODE_INVALID_REQUEST, "database_id is required", false)
			return
		}
		authService, err = s.serviceResolver.DatabaseAuth(databaseID)
		if err != nil {
			_ = s.writeProtobufError(conn, handshakeEnvelope.GetRequestId(), databaseID, protocolv1.ErrorCode_ERROR_CODE_INTERNAL, "authentication service unavailable", true)
			return
		}
	}
	authRequired := authService != nil && authService.Enabled()
	role := auth.RoleAdmin
	principal := auth.UserRecord{Username: "anonymous", Role: auth.RoleAdmin}
	var issuedToken, issuedSessionID string
	var authEnvelope *protocolv1.Envelope
	var readErr error
	var names []string
	if catalog && !authRequired {
		names, err = s.serviceResolver.ListDatabases()
		if err != nil {
			_ = s.writeProtobufError(conn, handshakeEnvelope.RequestId, "", protocolv1.ErrorCode_ERROR_CODE_INTERNAL, "catalog unavailable", true)
			return
		}
	}
	if err := s.writeProtobufEnvelope(conn, protobufResponse(handshakeEnvelope.GetRequestId(), databaseID, &protocolv1.Envelope{
		Body: &protocolv1.Envelope_HandshakeResponse{HandshakeResponse: &protocolv1.HandshakeResponse{
			ServerVersion:    domain.EEGDBVersion,
			StudyIdentifiers: true,
			AuthRequired:     authRequired,
			Databases:        names,
		}},
	})); err != nil {
		return
	}

	if catalog && !authRequired {
		return
	}
	if authRequired {
		authEnvelope, readErr = reader.ReadEnvelope()
		if readErr != nil {
			s.logger.Warn("protobuf auth read failed", "remote", remoteAddr, "err", readErr)
			return
		}
		authRequest := authEnvelope.GetAuthRequest()
		if authRequest == nil || authEnvelope.GetDatabaseId() != databaseID {
			_ = s.writeProtobufError(conn, authEnvelope.GetRequestId(), databaseID, protocolv1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, "expected auth request for the selected database", false)
			return
		}
		token := authRequest.GetAccessToken()
		if authRequest.Username != "" || authRequest.Password != "" {
			_, secure := conn.(*tls.Conn)
			if token != "" || authRequest.Username == "" || authRequest.Password == "" || (!secure && !s.trustedProxies.Enabled()) {
				_ = s.writeProtobufError(conn, authEnvelope.RequestId, databaseID, protocolv1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, "password login requires TLS and exclusive credentials", false)
				return
			}
			loginCtx := auth.WithAuditMetadata(ctx, auth.AuditMetadata{RemoteAddr: remoteAddr, RequestID: connectionID})
			issuedToken, issuedSessionID, err = s.passwordLogin(loginCtx, authRequest)
			if err != nil {
				_ = s.writeProtobufEnvelope(conn, protobufResponse(authEnvelope.RequestId, databaseID, &protocolv1.Envelope{Body: &protocolv1.Envelope_AuthResponse{AuthResponse: &protocolv1.AuthResponse{}}}))
				return
			}
			token = issuedToken
			// Revoke an undelivered token if authorization or database acquisition fails.
			defer func() {
				if issuedToken != "" {
					lease, e := s.serviceResolver.AcquireProcess()
					if e == nil {
						defer lease.Release()
						_ = lease.Services.AuthService.RevokeSession(context.WithoutCancel(loginCtx), issuedSessionID)
					}
				}
			}()
		}
		record, authErr := authService.ValidateAccessToken(ctx, token)
		if authErr != nil || (!catalog && record.Role == "") {
			s.logger.Warn("tcp auth failed", "remote", remoteAddr, "client", handshake.GetClientName(), "err", authErr)
			_ = s.writeProtobufEnvelope(conn, protobufResponse(authEnvelope.GetRequestId(), databaseID, &protocolv1.Envelope{
				Body: &protocolv1.Envelope_AuthResponse{AuthResponse: &protocolv1.AuthResponse{Authenticated: false}},
			}))
			return
		}
		if catalog {
			finish, e := record.Session.BeginRequest(ctx)
			if e != nil {
				_ = s.writeProtobufError(conn, authEnvelope.RequestId, "", protocolv1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, "session unavailable", false)
				return
			}
			defer finish()
			names, e = s.readableDatabases(ctx, token)
			if e != nil {
				_ = s.writeProtobufError(conn, authEnvelope.RequestId, "", protocolv1.ErrorCode_ERROR_CODE_INTERNAL, "catalog unavailable", true)
				return
			}
			reply := &protocolv1.AuthResponse{Authenticated: true, AccessToken: issuedToken, Databases: names}
			if s.writeProtobufEnvelope(conn, protobufResponse(authEnvelope.RequestId, "", &protocolv1.Envelope{Body: &protocolv1.Envelope_AuthResponse{AuthResponse: reply}})) == nil {
				issuedToken = ""
			}
			return
		}
		role = record.Role
		principal = record
	}
	services, release, err := s.servicesForDatabase(databaseID)
	if err != nil {
		if authRequired {
			_ = s.writeProtobufEnvelope(conn, protobufResponse(authEnvelope.GetRequestId(), databaseID, &protocolv1.Envelope{
				Body: &protocolv1.Envelope_AuthResponse{AuthResponse: &protocolv1.AuthResponse{Authenticated: false}},
			}))
		} else {
			_ = s.writeProtobufError(conn, handshakeEnvelope.GetRequestId(), databaseID, protocolv1.ErrorCode_ERROR_CODE_NOT_FOUND, "database not found", false)
		}
		return
	}
	defer release()
	session := &protobufSession{TCPServer: s, services: services, databaseID: databaseID, userID: principal.ID, username: principal.Username, role: role}
	if authRequired {
		finish, err := principal.Session.BeginRequest(ctx)
		if err != nil {
			_ = s.writeProtobufError(conn, authEnvelope.GetRequestId(), databaseID, protocolv1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, "session unavailable", false)
			return
		}
		err = s.writeProtobufEnvelope(conn, protobufResponse(authEnvelope.GetRequestId(), databaseID, &protocolv1.Envelope{
			Body: &protocolv1.Envelope_AuthResponse{AuthResponse: &protocolv1.AuthResponse{
				Authenticated: true, AccessToken: issuedToken,
				Role: string(role),
			}},
		}))
		finish()
		if err != nil {
			return
		}
	}

	issuedToken = ""
	_ = conn.SetReadDeadline(time.Time{})
	s.logger.Info("handshake complete",
		"connection_id", connectionID,
		"remote", remoteAddr,
		"client", handshake.GetClientName(),
		"database_id", databaseID,
		"version", ProtobufProtocolVersion)

	idleDeadline := principal.Session.IdleDeadline()
	consecutiveInvalid := 0
	for {
		select {
		case <-s.stopCh:
			return
		default:
		}

		s.setProtobufReadDeadline(conn, idleDeadline)
		envelope, readErr := reader.ReadEnvelope()
		if !idleDeadline.IsZero() && !time.Now().Before(idleDeadline) {
			return
		}
		if readErr != nil {
			if isNetworkTimeout(readErr) {
				s.readTimeouts.Add(1)
				logging.ObserveOperation("tcp_read_timeout", 0)
				s.logger.Debug("tcp read timeout", "remote", remoteAddr)
				continue
			}
			if IsRecoverableFrameError(readErr) {
				consecutiveInvalid++
				totalInvalid := s.invalidFrames.Add(1)
				logging.ObserveOperation("tcp_invalid_frame", 0)
				if shouldLogInvalidFrame(totalInvalid) {
					s.logger.Warn("recoverable protobuf frame error",
						"remote", remoteAddr,
						"consecutive", consecutiveInvalid,
						"total", totalInvalid,
						"err", readErr)
				}
				if err := s.writeProtobufError(conn, 0, databaseID, protocolv1.ErrorCode_ERROR_CODE_INVALID_FRAME, readErr.Error(), true); err != nil && !isNetworkTimeout(err) {
					return
				}
				time.Sleep(invalidFrameBackoff(consecutiveInvalid))
				continue
			}
			if !errors.Is(readErr, io.EOF) {
				s.logger.Warn("protobuf read error", "remote", remoteAddr, "err", readErr)
			}
			return
		}
		consecutiveInvalid = 0

		requestStarted := time.Now()
		messageName := protobufMessageName(envelope)
		if envelope.GetDatabaseId() != databaseID {
			_ = s.writeProtobufError(conn, envelope.GetRequestId(), databaseID, protocolv1.ErrorCode_ERROR_CODE_INVALID_REQUEST, "database_id must match the handshake database", false)
			s.logProtobufRequest(connectionID, envelope.GetRequestId(), databaseID, remoteAddr, handshake.GetClientName(), messageName, proto.Size(envelope), "invalid_database", requestStarted)
			continue
		}
		if authRequired {
			record, authErr := principal.Session.Revalidate(ctx)
			if authErr != nil {
				_ = s.writeProtobufError(conn, envelope.GetRequestId(), databaseID, protocolv1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, "session expired or revoked", false)
				return
			}
			principal = record
			role = record.Role
			session.role = record.Role
		}
		if !allowsProtobufMessage(role, envelope) {
			_ = s.writeProtobufError(conn, envelope.GetRequestId(), databaseID, protocolv1.ErrorCode_ERROR_CODE_FORBIDDEN, "forbidden", false)
			s.logProtobufRequest(connectionID, envelope.GetRequestId(), databaseID, remoteAddr, handshake.GetClientName(), messageName, proto.Size(envelope), "forbidden", requestStarted)
			continue
		}

		if protobufPermission(envelope) == 0 {
			_ = s.writeProtobufError(conn, envelope.GetRequestId(), databaseID, protocolv1.ErrorCode_ERROR_CODE_UNSUPPORTED_MESSAGE, "unsupported request body", false)
			continue
		}
		finish, err := principal.Session.BeginRequest(ctx)
		if err != nil {
			_ = s.writeProtobufError(conn, envelope.GetRequestId(), databaseID, protocolv1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, "session unavailable", false)
			return
		}
		response, closeConnection := session.dispatchProtobufEnvelope(ctx, conn, envelope)
		outcome := "handled"
		if response != nil {
			if err := s.writeProtobufEnvelope(conn, response); err != nil {
				s.logger.Warn("protobuf response failed", "remote", remoteAddr, "err", err)
				outcome = "write_error"
				if isNetworkTimeout(err) {
					closeConnection = false
				} else {
					closeConnection = true
				}
			} else if response.GetErrorResponse() != nil {
				outcome = "error"
			}
		}
		finish()
		idleDeadline = principal.Session.IdleDeadline()
		s.logProtobufRequest(connectionID, envelope.GetRequestId(), databaseID, remoteAddr, handshake.GetClientName(), messageName, proto.Size(envelope), outcome, requestStarted)
		if closeConnection {
			return
		}
	}
}

func (s *TCPServer) setProtobufReadDeadline(conn net.Conn, deadline time.Time) {
	if s.readTimeout > 0 {
		readDeadline := time.Now().Add(s.readTimeout)
		if deadline.IsZero() || readDeadline.Before(deadline) {
			deadline = readDeadline
		}
	}
	_ = conn.SetReadDeadline(deadline)
}

func (s *TCPServer) writeProtobufEnvelope(conn net.Conn, envelope *protocolv1.Envelope) error {
	if s.writeTimeout > 0 {
		_ = conn.SetWriteDeadline(time.Now().Add(s.writeTimeout))
	} else {
		_ = conn.SetWriteDeadline(time.Time{})
	}
	err := WriteProtobufEnvelope(conn, envelope)
	if isNetworkTimeout(err) {
		s.writeTimeouts.Add(1)
		logging.ObserveOperation("tcp_write_timeout", 0)
	}
	return err
}

func (s *TCPServer) writeProtobufError(conn net.Conn, requestID uint64, databaseID string, code protocolv1.ErrorCode, message string, retryable bool) error {
	return s.writeProtobufEnvelope(conn, protobufResponse(requestID, databaseID, protobufErrorEnvelope(code, message, retryable)))
}

func isNetworkTimeout(err error) bool {
	var networkError net.Error
	return errors.As(err, &networkError) && networkError.Timeout()
}

func shouldLogInvalidFrame(total uint64) bool {
	return total <= 3 || total&(total-1) == 0
}

func invalidFrameBackoff(consecutive int) time.Duration {
	if consecutive < 1 {
		return 0
	}
	if consecutive > 8 {
		consecutive = 8
	}
	return time.Duration(1<<(consecutive-1)) * time.Millisecond
}

func protobufResponse(requestID uint64, databaseID string, envelope *protocolv1.Envelope) *protocolv1.Envelope {
	envelope.ProtocolVersion = ProtobufProtocolVersion
	envelope.RequestId = requestID
	envelope.DatabaseId = databaseID
	return envelope
}

// Bound concurrent Argon2 work independently of the number of open sockets.
func (s *TCPServer) passwordLogin(ctx context.Context, req *protocolv1.AuthRequest) (string, string, error) {
	select {
	case s.passwordSlots <- struct{}{}:
		defer func() { <-s.passwordSlots }()
	case <-ctx.Done():
		return "", "", ctx.Err()
	default:
		return "", "", domain.Busy("login capacity reached")
	}
	lease, err := s.serviceResolver.AcquireProcess()
	if err != nil {
		return "", "", err
	}
	defer lease.Release()
	token, claims, err := lease.Services.AuthService.Login(ctx, req.Username, req.Password)
	return token, claims.SessionID, err
}

// Catalog entries are names, never grants. Database sessions authorize again on open.
func (s *TCPServer) readableDatabases(ctx context.Context, token string) ([]string, error) {
	names, err := s.serviceResolver.ListDatabases()
	if err != nil {
		return nil, err
	}
	var visible []string
	for _, name := range names {
		svc, err := s.serviceResolver.DatabaseAuth(name)
		if err != nil {
			return nil, err
		}
		if svc == nil || !svc.Enabled() {
			continue
		}
		record, err := svc.ValidateAccessToken(ctx, token)
		if err != nil {
			return nil, err
		}
		if auth.Allows(record.Role, auth.PermissionRead) {
			visible = append(visible, name)
		}
	}
	return visible, nil
}
