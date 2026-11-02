package tcpapi

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/eegdb/eegdb/internal/application"
	protocolv1 "github.com/eegdb/eegdb/internal/gen/eegdb/v1"
	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/errdefs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProtobufMessageAuthorization(t *testing.T) {
	read := &protocolv1.Envelope{Body: &protocolv1.Envelope_ReadBatchRequest{ReadBatchRequest: &protocolv1.ReadBatchRequest{}}}
	write := &protocolv1.Envelope{Body: &protocolv1.Envelope_WriteBatchRequest{WriteBatchRequest: &protocolv1.WriteBatchRequest{}}}

	assert.True(t, allowsProtobufMessage(auth.RoleRead, read))
	assert.False(t, allowsProtobufMessage(auth.RoleRead, write))
	assert.True(t, allowsProtobufMessage(auth.RoleWrite, read))
	assert.True(t, allowsProtobufMessage(auth.RoleWrite, write))
	assert.True(t, allowsProtobufMessage(auth.RoleAdmin, write))
}

func TestDispatchProtobufHeartbeatCorrelatesRequest(t *testing.T) {
	server := &protobufSession{TCPServer: NewTCPServer(nil, TCPServerConfig{}, nil), services: tcpTestServices(), databaseID: "default"}
	request := &protocolv1.Envelope{
		ProtocolVersion: ProtobufProtocolVersion,
		RequestId:       42,
		DatabaseId:      "default",
		Body: &protocolv1.Envelope_HeartbeatRequest{
			HeartbeatRequest: &protocolv1.HeartbeatRequest{},
		},
	}

	response, closeConnection := server.dispatchProtobufEnvelope(context.Background(), nil, request)

	require.False(t, closeConnection)
	require.NotNil(t, response.GetHeartbeatResponse())
	assert.Equal(t, uint64(42), response.GetRequestId())
	assert.Equal(t, ProtobufProtocolVersion, response.GetProtocolVersion())
	assert.Positive(t, response.GetHeartbeatResponse().GetServerTimeUnixMs())
}

func TestDispatchProtobufUnsupportedResponseDoesNotClose(t *testing.T) {
	server := &protobufSession{TCPServer: NewTCPServer(nil, TCPServerConfig{}, nil), services: tcpTestServices(), databaseID: "default"}
	request := &protocolv1.Envelope{
		ProtocolVersion: ProtobufProtocolVersion,
		RequestId:       7,
		DatabaseId:      "default",
		Body: &protocolv1.Envelope_HandshakeResponse{
			HandshakeResponse: &protocolv1.HandshakeResponse{},
		},
	}

	response, closeConnection := server.dispatchProtobufEnvelope(context.Background(), nil, request)

	require.False(t, closeConnection)
	assert.Equal(t, protocolv1.ErrorCode_ERROR_CODE_UNSUPPORTED_MESSAGE, response.GetErrorResponse().GetCode())
	assert.Equal(t, uint64(7), response.GetRequestId())
}

type contextCapturingStudyService struct {
	application.StudyService
	received chan context.Context
}

func (s contextCapturingStudyService) CreateStudyMetadata(ctx context.Context, study *domain.StudyMetadata) (*domain.StudyMetadata, error) {
	s.received <- ctx
	return study, nil
}

func TestDispatchProtobufPassesSessionContext(t *testing.T) {
	services := tcpTestServices()
	received := make(chan context.Context, 1)
	services.StudyService = contextCapturingStudyService{
		StudyService: services.StudyService,
		received:     received,
	}
	server := &protobufSession{TCPServer: NewTCPServer(nil, TCPServerConfig{}, nil), services: services, databaseID: "default"}
	type contextKey struct{}
	sessionCtx := context.WithValue(context.Background(), contextKey{}, "session")
	request := &protocolv1.Envelope{
		ProtocolVersion: ProtobufProtocolVersion,
		RequestId:       8,
		DatabaseId:      "default",
		Body: &protocolv1.Envelope_CreateStudyRequest{
			CreateStudyRequest: &protocolv1.CreateStudyRequest{Name: "context-test"},
		},
	}

	response, closeConnection := server.dispatchProtobufEnvelope(sessionCtx, nil, request)

	require.False(t, closeConnection)
	require.NotNil(t, response.GetCreateStudyResponse())
	assert.Same(t, sessionCtx, <-received)
}

func TestProtobufServiceErrorClassification(t *testing.T) {
	tests := []struct {
		err       error
		code      protocolv1.ErrorCode
		retryable bool
	}{
		{errdefs.NotFound("study", "s1"), protocolv1.ErrorCode_ERROR_CODE_NOT_FOUND, false},
		{errdefs.AlreadyExists("study", "s1"), protocolv1.ErrorCode_ERROR_CODE_CONFLICT, false},
		{errdefs.LimitExceeded("sample limit exceeded"), protocolv1.ErrorCode_ERROR_CODE_LIMIT_EXCEEDED, false},
		{errdefs.InvalidArgument("channel out of range"), protocolv1.ErrorCode_ERROR_CODE_INVALID_REQUEST, false},
		{errors.New("disk temporarily unavailable"), protocolv1.ErrorCode_ERROR_CODE_INTERNAL, true},
	}
	for _, test := range tests {
		t.Run(test.err.Error(), func(t *testing.T) {
			converted, ok := protobufServiceError(test.err).(*protobufRequestError)
			require.True(t, ok)
			assert.Equal(t, test.code, converted.code)
			assert.Equal(t, test.retryable, converted.retryable)
		})
	}
}

func TestInvalidFrameBackoffIsBounded(t *testing.T) {
	assert.Zero(t, invalidFrameBackoff(0))
	assert.Equal(t, time.Millisecond, invalidFrameBackoff(1))
	assert.Equal(t, 128*time.Millisecond, invalidFrameBackoff(8))
	assert.Equal(t, 128*time.Millisecond, invalidFrameBackoff(100))
	assert.True(t, shouldLogInvalidFrame(1))
	assert.True(t, shouldLogInvalidFrame(8))
	assert.False(t, shouldLogInvalidFrame(9))
}
