package tcpapi

import (
	"context"
	"errors"
	"fmt"
	storageapi "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"net"
	"time"

	"github.com/EEG-DB/eeg-db/internal/application"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	"github.com/EEG-DB/eeg-db/pkg/logging"
	protocolv1 "github.com/EEG-DB/eeg-db/proto/gen/go/eegdb/v1"
)

type protobufRequestError struct {
	code      protocolv1.ErrorCode
	message   string
	retryable bool
}

type protobufSession struct {
	*TCPServer
	services   application.TCPServices
	databaseID string
	userID     int64
	username   string
	role       auth.Role
}

func (e *protobufRequestError) Error() string { return e.message }

func invalidProtobufRequest(format string, args ...any) error {
	return &protobufRequestError{
		code:    protocolv1.ErrorCode_ERROR_CODE_INVALID_REQUEST,
		message: fmt.Sprintf(format, args...),
	}
}

func protobufServiceError(err error) error {
	if err == nil {
		return nil
	}
	message := err.Error()
	code := protocolv1.ErrorCode_ERROR_CODE_INTERNAL
	retryable := true
	switch {
	case errors.Is(err, storageapi.ErrNotFound):
		code = protocolv1.ErrorCode_ERROR_CODE_NOT_FOUND
		retryable = false
	case errors.Is(err, storageapi.ErrAlreadyExists), errors.Is(err, storageapi.ErrConflict):
		code = protocolv1.ErrorCode_ERROR_CODE_CONFLICT
		retryable = false
	case errors.Is(err, storageapi.ErrLimitExceeded):
		code = protocolv1.ErrorCode_ERROR_CODE_LIMIT_EXCEEDED
		retryable = false
	case errors.Is(err, storageapi.ErrInvalidArgument):
		code = protocolv1.ErrorCode_ERROR_CODE_INVALID_REQUEST
		retryable = false
	case errors.Is(err, storageapi.ErrBusy), errors.Is(err, storageapi.ErrCatalogUnavailable), errors.Is(err, storageapi.ErrCatalogMismatch):
		code = protocolv1.ErrorCode_ERROR_CODE_CONFLICT
	}
	return &protobufRequestError{
		code:      code,
		message:   message,
		retryable: retryable,
	}
}

func (s *protobufSession) dispatchProtobufEnvelope(ctx context.Context, conn net.Conn, request *protocolv1.Envelope) (*protocolv1.Envelope, bool) {
	// 会话层已完成帧校验、握手、认证和权限判断；这里仅把 oneof 消息分派到
	// application 服务，并保证响应沿用原 request_id/database_id 供客户端配对。
	var (
		response *protocolv1.Envelope
		err      error
	)
	switch body := request.GetBody().(type) {
	case *protocolv1.Envelope_PersonRequest, *protocolv1.Envelope_AnnotationRequest, *protocolv1.Envelope_DuplicatesRequest, *protocolv1.Envelope_DatasetRequest, *protocolv1.Envelope_WindowsRequest:
		response, err = s.handleResearch(ctx, conn, request)
	case *protocolv1.Envelope_HeartbeatRequest:
		response = &protocolv1.Envelope{Body: &protocolv1.Envelope_HeartbeatResponse{
			HeartbeatResponse: &protocolv1.HeartbeatResponse{ServerTimeUnixMs: time.Now().UnixMilli()},
		}}
	case *protocolv1.Envelope_CloseRequest:
		return nil, true
	case *protocolv1.Envelope_CreateStudyRequest:
		response, err = s.handleProtobufCreateStudy(ctx, conn, body.CreateStudyRequest)
	case *protocolv1.Envelope_ListStudiesRequest:
		response, err = s.handleProtobufListStudies(ctx, conn)
	case *protocolv1.Envelope_GetStudyRequest:
		response, err = s.handleProtobufGetStudy(ctx, conn, body.GetStudyRequest)
	case *protocolv1.Envelope_SearchStudiesRequest:
		response, err = s.handleProtobufSearchStudies(ctx, conn, body.SearchStudiesRequest)
	case *protocolv1.Envelope_UpdateStudyRequest:
		response, err = s.handleProtobufUpdateStudy(ctx, conn, body.UpdateStudyRequest)
	case *protocolv1.Envelope_DeleteStudyRequest:
		response, err = s.handleProtobufDeleteStudy(ctx, conn, body.DeleteStudyRequest)
	case *protocolv1.Envelope_WriteSampleRequest:
		response, err = s.handleProtobufWriteSample(ctx, conn, body.WriteSampleRequest)
	case *protocolv1.Envelope_WriteBatchRequest:
		response, err = s.handleProtobufWriteBatch(ctx, conn, body.WriteBatchRequest)
	case *protocolv1.Envelope_ReadBatchRequest:
		response, err = s.handleProtobufReadBatch(ctx, conn, body.ReadBatchRequest)
	case *protocolv1.Envelope_ReadCompressedBatchRequest:
		response, err = s.handleProtobufReadCompressedBatch(ctx, conn, body.ReadCompressedBatchRequest)
	case *protocolv1.Envelope_QueryChannelRequest:
		response, err = s.handleProtobufQueryChannel(ctx, conn, body.QueryChannelRequest)
	case *protocolv1.Envelope_FlushStudyRequest:
		response, err = s.handleProtobufFlushStudy(ctx, conn, body.FlushStudyRequest)
	case *protocolv1.Envelope_WriteEventsRequest:
		response, err = s.handleProtobufWriteEvents(ctx, conn, body.WriteEventsRequest)
	case *protocolv1.Envelope_ReadEventsRequest:
		response, err = s.handleProtobufReadEvents(ctx, conn, body.ReadEventsRequest)
	case *protocolv1.Envelope_StatsRequest:
		response, err = s.handleProtobufStats(ctx)
	default:
		err = &protobufRequestError{
			code:    protocolv1.ErrorCode_ERROR_CODE_UNSUPPORTED_MESSAGE,
			message: fmt.Sprintf("unsupported request body %T", body),
		}
	}
	if err != nil {
		// 将领域错误统一收敛为稳定的线协议错误码，避免把 Go 错误类型泄漏给客户端。
		requestErr, ok := err.(*protobufRequestError)
		if !ok {
			requestErr = &protobufRequestError{code: protocolv1.ErrorCode_ERROR_CODE_INTERNAL, message: err.Error()}
		}
		response = protobufErrorEnvelope(requestErr.code, requestErr.message, requestErr.retryable)
	}
	return protobufResponse(request.GetRequestId(), request.GetDatabaseId(), response), false
}

func protobufErrorEnvelope(code protocolv1.ErrorCode, message string, retryable bool) *protocolv1.Envelope {
	return &protocolv1.Envelope{Body: &protocolv1.Envelope_ErrorResponse{
		ErrorResponse: &protocolv1.ErrorResponse{Code: code, Message: message, Retryable: retryable},
	}}
}

func allowsProtobufMessage(role auth.Role, envelope *protocolv1.Envelope) bool {
	return auth.Allows(role, protobufPermission(envelope))
}

func protobufPermission(envelope *protocolv1.Envelope) auth.Permission {
	if person := envelope.GetPersonRequest(); person != nil {
		if person.Operation == protocolv1.PersonRequest_LOOKUP {
			return auth.PermissionRead
		}
		return auth.PermissionAdmin
	}
	if a := envelope.GetAnnotationRequest(); a != nil {
		switch a.Operation {
		case protocolv1.AnnotationRequest_HISTORY, protocolv1.AnnotationRequest_GET, protocolv1.AnnotationRequest_GET_TASK, protocolv1.AnnotationRequest_LIST_TASKS:
			return auth.PermissionRead
		default:
			return auth.PermissionWrite
		}
	}
	if d := envelope.GetDatasetRequest(); d != nil {
		switch d.Operation {
		case protocolv1.DatasetRequest_GET, protocolv1.DatasetRequest_LIST, protocolv1.DatasetRequest_CHECK:
			return auth.PermissionRead
		default:
			return auth.PermissionWrite
		}
	}
	if envelope.GetWindowsRequest() != nil || envelope.GetDuplicatesRequest() != nil {
		return auth.PermissionRead
	}
	switch envelope.GetBody().(type) {
	case *protocolv1.Envelope_HeartbeatRequest,
		*protocolv1.Envelope_CloseRequest,
		*protocolv1.Envelope_StatsRequest,
		*protocolv1.Envelope_ListStudiesRequest,
		*protocolv1.Envelope_GetStudyRequest,
		*protocolv1.Envelope_SearchStudiesRequest,
		*protocolv1.Envelope_ReadBatchRequest,
		*protocolv1.Envelope_ReadCompressedBatchRequest,
		*protocolv1.Envelope_QueryChannelRequest,
		*protocolv1.Envelope_ReadEventsRequest:
		return auth.PermissionRead
	case *protocolv1.Envelope_CreateStudyRequest,
		*protocolv1.Envelope_UpdateStudyRequest,
		*protocolv1.Envelope_DeleteStudyRequest,
		*protocolv1.Envelope_WriteSampleRequest,
		*protocolv1.Envelope_WriteBatchRequest,
		*protocolv1.Envelope_FlushStudyRequest,
		*protocolv1.Envelope_WriteEventsRequest:
		return auth.PermissionWrite
	default:
		return 0
	}
}

func protobufMessageName(envelope *protocolv1.Envelope) string {
	switch envelope.GetBody().(type) {
	case *protocolv1.Envelope_PersonRequest:
		return "person"
	case *protocolv1.Envelope_AnnotationRequest:
		return "annotation"
	case *protocolv1.Envelope_DuplicatesRequest:
		return "duplicates"
	case *protocolv1.Envelope_DatasetRequest:
		return "dataset"
	case *protocolv1.Envelope_WindowsRequest:
		return "windows"

	case *protocolv1.Envelope_HeartbeatRequest:
		return "heartbeat"
	case *protocolv1.Envelope_CloseRequest:
		return "close"
	case *protocolv1.Envelope_StatsRequest:
		return "stats"
	case *protocolv1.Envelope_CreateStudyRequest:
		return "create_study"
	case *protocolv1.Envelope_ListStudiesRequest:
		return "list_studies"
	case *protocolv1.Envelope_GetStudyRequest:
		return "get_study"
	case *protocolv1.Envelope_SearchStudiesRequest:
		return "search_studies"
	case *protocolv1.Envelope_UpdateStudyRequest:
		return "update_study"
	case *protocolv1.Envelope_DeleteStudyRequest:
		return "delete_study"
	case *protocolv1.Envelope_WriteSampleRequest:
		return "write_sample"
	case *protocolv1.Envelope_WriteBatchRequest:
		return "write_batch"
	case *protocolv1.Envelope_ReadBatchRequest:
		return "read_batch"
	case *protocolv1.Envelope_ReadCompressedBatchRequest:
		return "read_compressed_batch"
	case *protocolv1.Envelope_QueryChannelRequest:
		return "query_channel"
	case *protocolv1.Envelope_FlushStudyRequest:
		return "flush_study"
	case *protocolv1.Envelope_WriteEventsRequest:
		return "write_events"
	case *protocolv1.Envelope_ReadEventsRequest:
		return "read_events"
	default:
		return "unknown"
	}
}

func (s *TCPServer) logProtobufRequest(connectionID string, requestID uint64, databaseID, remote, client, messageName string, payloadBytes int, outcome string, started time.Time) {
	elapsed := time.Since(started)
	operation := "tcp_" + messageName
	logging.ObserveOperation(operation, elapsed)
	args := []any{
		"protocol", "tcp",
		"connection_id", connectionID,
		"request_id", requestID,
		"database_id", databaseID,
		"remote", remote,
		"client", client,
		"message", messageName,
		"payload_bytes", payloadBytes,
		"outcome", outcome,
		"duration_ms", elapsed.Milliseconds(),
	}
	if s.accessLog {
		s.accessLogger.Info("tcp access", append([]any{"category", "access"}, args...)...)
	}
	if logging.PerfEnabled() && elapsed >= logging.SlowThreshold() {
		perfArgs := append([]any{"category", "perf"}, args...)
		perfArgs = append(perfArgs, "slow", true, "op_name", operation)
		s.logger.Warn("slow tcp request", perfArgs...)
	}
}
