package tcpapi

import (
	"testing"

	protocolv1 "github.com/eegdb/eegdb/internal/gen/eegdb/v1"
	"github.com/eegdb/eegdb/pkg/auth"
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
	server := NewTCPServerWithService(tcpServiceStub{}, TCPServerConfig{}, nil)
	request := &protocolv1.Envelope{
		ProtocolVersion: ProtobufProtocolVersion,
		RequestId:       42,
		Body: &protocolv1.Envelope_HeartbeatRequest{
			HeartbeatRequest: &protocolv1.HeartbeatRequest{},
		},
	}

	response, closeConnection := server.dispatchProtobufEnvelope(nil, request)

	require.False(t, closeConnection)
	require.NotNil(t, response.GetHeartbeatResponse())
	assert.Equal(t, uint64(42), response.GetRequestId())
	assert.Equal(t, ProtobufProtocolVersion, response.GetProtocolVersion())
	assert.Positive(t, response.GetHeartbeatResponse().GetServerTimeUnixMs())
}

func TestDispatchProtobufUnsupportedResponseDoesNotClose(t *testing.T) {
	server := NewTCPServerWithService(tcpServiceStub{}, TCPServerConfig{}, nil)
	request := &protocolv1.Envelope{
		ProtocolVersion: ProtobufProtocolVersion,
		RequestId:       7,
		Body: &protocolv1.Envelope_HandshakeResponse{
			HandshakeResponse: &protocolv1.HandshakeResponse{},
		},
	}

	response, closeConnection := server.dispatchProtobufEnvelope(nil, request)

	require.False(t, closeConnection)
	assert.Equal(t, protocolv1.ErrorCode_ERROR_CODE_UNSUPPORTED_MESSAGE, response.GetErrorResponse().GetCode())
	assert.Equal(t, uint64(7), response.GetRequestId())
}
