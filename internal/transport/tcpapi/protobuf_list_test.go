package tcpapi

import (
	"context"
	"errors"
	"net"
	"testing"

	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/EEG-DB/eeg-db/internal/application"
	protocolv1 "github.com/EEG-DB/eeg-db/proto/gen/go/eegdb/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

type batchCatalog struct {
	application.StudyService
	calls   int
	studies []*domain.StudyMetadata
	err     error
}

func (s *batchCatalog) ListStudyMetadata(context.Context) ([]*domain.StudyMetadata, error) {
	s.calls++
	return s.studies, s.err
}

func TestListStudiesReturnsCompleteBatchOrError(t *testing.T) {
	catalog := &batchCatalog{studies: []*domain.StudyMetadata{
		{StudyID: "b", Name: "first", NumSamples: 123, Channels: []domain.ChannelDef{{Label: "F3", SampleRate: 128}}},
		{StudyID: "a", Name: "second", Attributes: domain.StudyAttrs{Lab: "lab"}},
	}}
	services := tcpTestServices()
	services.StudyService = catalog
	session := &protobufSession{TCPServer: NewTCPServer(nil, TCPServerConfig{}, nil), services: services, databaseID: "default"}
	conn, peer := net.Pipe()
	defer conn.Close()
	defer peer.Close()
	request := &protocolv1.Envelope{ProtocolVersion: ProtobufProtocolVersion, RequestId: 42, DatabaseId: "default", Body: &protocolv1.Envelope_ListStudiesRequest{ListStudiesRequest: &protocolv1.ListStudiesRequest{}}}
	response, closeConnection := session.dispatchProtobufEnvelope(context.Background(), conn, request)
	require.False(t, closeConnection)
	require.Equal(t, 1, catalog.calls)
	got := response.GetListStudiesResponse().GetStudies()
	require.Len(t, got, len(catalog.studies))
	for i, study := range catalog.studies {
		require.True(t, proto.Equal(studyToProto(study), got[i]))
	}
	catalog.err = errors.New("catalog unavailable")
	response, closeConnection = session.dispatchProtobufEnvelope(context.Background(), conn, request)
	require.False(t, closeConnection)
	require.Equal(t, 2, catalog.calls)
	require.Nil(t, response.GetListStudiesResponse())
	require.Equal(t, protocolv1.ErrorCode_ERROR_CODE_INTERNAL, response.GetErrorResponse().GetCode())
}
