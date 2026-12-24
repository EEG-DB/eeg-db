package tcpapi_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"math"
	"net"
	"strconv"
	"testing"
	"time"

	db "github.com/EEG-DB/eegdb-storage/pkg/storage"
	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/EEG-DB/eeg-db/internal/bootstrap"
	protocolv1 "github.com/EEG-DB/eeg-db/proto/gen/go/eegdb/v1"
	"github.com/EEG-DB/eeg-db/internal/transport/tcpapi"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	"github.com/EEG-DB/eeg-db/pkg/ipallow"
	dbserver "github.com/EEG-DB/eeg-db/pkg/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProtobufTCPWriteReadAndEvents(t *testing.T) {
	database, conn, reader := startProtobufServer(t)
	requestID := uint64(10)

	create := exchange(t, conn, reader, envelope(requestID, &protocolv1.Envelope{
		Body: &protocolv1.Envelope_CreateStudyRequest{CreateStudyRequest: &protocolv1.CreateStudyRequest{
			Name: "tcp-test",
			Channels: []*protocolv1.ChannelDefinition{{
				ChannelId: 0, Label: "F3", SampleRate: 512, DataType: protocolv1.DataType_DATA_TYPE_FLOAT32,
			}},
		}},
	}))
	studyID := create.GetCreateStudyResponse().GetStudy().GetStudyId()
	require.NotEmpty(t, studyID)

	requestID++
	emptyName := ""
	update := exchange(t, conn, reader, envelope(requestID, &protocolv1.Envelope{
		Body: &protocolv1.Envelope_UpdateStudyRequest{UpdateStudyRequest: &protocolv1.UpdateStudyRequest{
			StudyId: studyID,
			Name:    &emptyName,
			Attributes: &protocolv1.StudyAttributes{
				DeviceType: "tcp-device",
			},
		}},
	}))
	assert.Empty(t, update.GetUpdateStudyResponse().GetStudy().GetName())
	assert.Equal(t, "tcp-device", update.GetUpdateStudyResponse().GetStudy().GetAttributes().GetDeviceType())

	samples := []float32{1.25, 2.5, 3.75}
	raw := make([]byte, len(samples)*4)
	for i, value := range samples {
		putFloat32(raw[i*4:], value)
	}
	requestID++
	write := exchange(t, conn, reader, envelope(requestID, &protocolv1.Envelope{
		Body: &protocolv1.Envelope_WriteBatchRequest{WriteBatchRequest: &protocolv1.WriteBatchRequest{
			StudyId: studyID, ChannelId: 0, DataType: protocolv1.DataType_DATA_TYPE_FLOAT32,
			StartIndex: 0, SampleCount: uint32(len(samples)), SamplesLe: raw,
		}},
	}))
	assert.Equal(t, uint32(len(samples)), write.GetWriteBatchResponse().GetWritten())

	requestID++
	read := exchange(t, conn, reader, envelope(requestID, &protocolv1.Envelope{
		Body: &protocolv1.Envelope_ReadBatchRequest{ReadBatchRequest: &protocolv1.ReadBatchRequest{
			StudyId: studyID, ChannelId: 0, DataType: protocolv1.DataType_DATA_TYPE_FLOAT32,
			StartIndex: 0, SampleCount: uint32(len(samples)),
		}},
	}))
	assert.Equal(t, raw, read.GetReadBatchResponse().GetSamplesLe())

	requestID++
	eventWrite := exchange(t, conn, reader, envelope(requestID, &protocolv1.Envelope{
		Body: &protocolv1.Envelope_WriteEventsRequest{WriteEventsRequest: &protocolv1.WriteEventsRequest{
			StudyId: studyID,
			Events:  []*protocolv1.Event{{Type: domain.EventTypeStimulus, Code: "S1", OnsetUs: 100}},
		}},
	}))
	assert.Equal(t, uint32(1), eventWrite.GetWriteEventsResponse().GetWritten())

	requestID++
	eventRead := exchange(t, conn, reader, envelope(requestID, &protocolv1.Envelope{
		Body: &protocolv1.Envelope_ReadEventsRequest{ReadEventsRequest: &protocolv1.ReadEventsRequest{StudyId: studyID}},
	}))
	require.Len(t, eventRead.GetReadEventsResponse().GetEvents(), 1)
	assert.Equal(t, "S1", eventRead.GetReadEventsResponse().GetEvents()[0].GetCode())

	requestID++
	stats := exchange(t, conn, reader, envelope(requestID, &protocolv1.Envelope{
		Body: &protocolv1.Envelope_StatsRequest{StatsRequest: &protocolv1.StatsRequest{}},
	})).GetStatsResponse()
	assert.Equal(t, uint64(1), stats.GetStudyCount())
	require.Len(t, stats.GetMemtables(), 1)
	assert.Equal(t, studyID, stats.GetMemtables()[0].GetStudyId())
	assert.Equal(t, int64(len(samples)), stats.GetMemtables()[0].GetRecordCount())
	assert.Positive(t, stats.GetMemtables()[0].GetSizeBytes())

	got, err := database.QueryChannelFloat32ByIndex(context.Background(), studyID, 0, 0, 3)
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestProtobufTCPDatabasesAreIsolated(t *testing.T) {
	databaseServer, err := dbserver.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	require.NoError(t, databaseServer.CreateDatabase("alpha"))
	require.NoError(t, databaseServer.CreateDatabase("beta"))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := tcpapi.NewTCPServer(bootstrap.NewDatabaseServiceResolver(databaseServer), tcpapi.TCPServerConfig{}, nil)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { require.NoError(t, server.Stop()) })

	connect := func(databaseID string) (net.Conn, *tcpapi.ProtobufFrameReader) {
		t.Helper()
		conn, err := net.Dial("tcp", listener.Addr().String())
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })
		reader := tcpapi.NewProtobufFrameReader(conn)
		handshakeRequest := envelope(1, &protocolv1.Envelope{
			Body: &protocolv1.Envelope_HandshakeRequest{HandshakeRequest: &protocolv1.HandshakeRequest{ClientName: "isolation-test"}},
		})
		handshakeRequest.DatabaseId = databaseID
		handshake := exchange(t, conn, reader, handshakeRequest)
		require.NotNil(t, handshake.GetHandshakeResponse())
		return conn, reader
	}

	alphaConn, alphaReader := connect("alpha")
	createRequest := envelope(2, &protocolv1.Envelope{
		Body: &protocolv1.Envelope_CreateStudyRequest{
			CreateStudyRequest: &protocolv1.CreateStudyRequest{Name: "Alpha"},
		},
	})
	createRequest.DatabaseId = "alpha"
	created := exchange(t, alphaConn, alphaReader, createRequest).GetCreateStudyResponse().GetStudy()
	require.NotEmpty(t, created.GetStudyId())

	switchRequest := envelope(3, &protocolv1.Envelope{
		Body: &protocolv1.Envelope_ListStudiesRequest{ListStudiesRequest: &protocolv1.ListStudiesRequest{}},
	})
	switchRequest.DatabaseId = "beta"
	require.NoError(t, tcpapi.WriteProtobufEnvelope(alphaConn, switchRequest))
	switchResponse, err := alphaReader.ReadEnvelope()
	require.NoError(t, err)
	require.Equal(t, protocolv1.ErrorCode_ERROR_CODE_INVALID_REQUEST, switchResponse.GetErrorResponse().GetCode())
	require.Equal(t, "alpha", switchResponse.GetDatabaseId())

	betaConn, betaReader := connect("beta")
	betaListRequest := envelope(2, &protocolv1.Envelope{
		Body: &protocolv1.Envelope_ListStudiesRequest{ListStudiesRequest: &protocolv1.ListStudiesRequest{}},
	})
	betaListRequest.DatabaseId = "beta"
	betaStudies := exchange(t, betaConn, betaReader, betaListRequest).GetListStudiesResponse().GetStudies()
	require.Empty(t, betaStudies)

	alphaListRequest := envelope(4, &protocolv1.Envelope{
		Body: &protocolv1.Envelope_ListStudiesRequest{ListStudiesRequest: &protocolv1.ListStudiesRequest{}},
	})
	alphaListRequest.DatabaseId = "alpha"
	alphaStudies := exchange(t, alphaConn, alphaReader, alphaListRequest).GetListStudiesResponse().GetStudies()
	require.Len(t, alphaStudies, 1)
	require.Equal(t, created.GetStudyId(), alphaStudies[0].GetStudyId())
	databaseNames, err := databaseServer.ListDatabases()
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"alpha", "beta", "default"}, databaseNames)
}

func TestAuthenticatedSessionRecoversFromMalformedFrames(t *testing.T) {
	_, conn, reader := startAuthenticatedProtobufServer(t)
	requestID := uint64(10)

	tests := []struct {
		name      string
		malformed func(t *testing.T) []byte
	}{
		{"magic", func(t *testing.T) []byte { return []byte("junk") }},
		{"length", func(t *testing.T) []byte {
			return append([]byte("EDB"), 0, 0, 0, 0)
		}},
		{"crc", func(t *testing.T) []byte {
			var frame bytes.Buffer
			require.NoError(t, tcpapi.WriteProtobufEnvelope(&frame, envelope(99, &protocolv1.Envelope{
				Body: &protocolv1.Envelope_HeartbeatRequest{HeartbeatRequest: &protocolv1.HeartbeatRequest{}},
			})))
			data := frame.Bytes()
			data[len(data)-1] ^= 0xff
			return data
		}},
		{"protobuf", func(t *testing.T) []byte {
			return rawEDBFrame([]byte{0xff})
		}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := conn.Write(test.malformed(t))
			require.NoError(t, err)
			require.NoError(t, tcpapi.WriteProtobufEnvelope(conn, envelope(requestID, &protocolv1.Envelope{
				Body: &protocolv1.Envelope_HeartbeatRequest{HeartbeatRequest: &protocolv1.HeartbeatRequest{}},
			})))

			frameError, err := reader.ReadEnvelope()
			require.NoError(t, err)
			assert.Equal(t, protocolv1.ErrorCode_ERROR_CODE_INVALID_FRAME, frameError.GetErrorResponse().GetCode())

			heartbeat, err := reader.ReadEnvelope()
			require.NoError(t, err)
			assert.Equal(t, requestID, heartbeat.GetRequestId())
			assert.NotNil(t, heartbeat.GetHeartbeatResponse())
			requestID++
		})
	}
}

func TestTCPServerStopBeforeStart(t *testing.T) {
	server := tcpapi.NewTCPServer(nil, tcpapi.TCPServerConfig{}, nil)
	require.NoError(t, server.Stop())
	require.NoError(t, server.Stop())

	done := make(chan error, 1)
	go func() { done <- server.Start(0) }()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("Start did not return after the server was stopped")
	}
}

func TestProtobufSessionSurvivesIdleReadTimeout(t *testing.T) {
	_, server, conn, reader := startProtobufServerWithConfig(t, tcpapi.TCPServerConfig{
		ReadTimeout: 25 * time.Millisecond,
	})
	time.Sleep(80 * time.Millisecond)

	heartbeat := exchange(t, conn, reader, envelope(2, &protocolv1.Envelope{
		Body: &protocolv1.Envelope_HeartbeatRequest{HeartbeatRequest: &protocolv1.HeartbeatRequest{}},
	}))
	require.NotNil(t, heartbeat.GetHeartbeatResponse())
	assert.Positive(t, server.Stats()["read_timeouts"])
}

func TestTCPAcceptRejectsDisallowedIP(t *testing.T) {
	databaseServer, err := dbserver.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = databaseServer.Close() })

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	_, portText, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	require.NoError(t, listener.Close())
	port, err := strconv.Atoi(portText)
	require.NoError(t, err)

	allowed, err := ipallow.New([]string{"10.0.0.0/8"})
	require.NoError(t, err)
	server := tcpapi.NewTCPServer(bootstrap.NewDatabaseServiceResolver(databaseServer), tcpapi.TCPServerConfig{AllowedIPs: allowed}, nil)
	go func() { _ = server.Start(port) }()
	t.Cleanup(func() { _ = server.Stop() })
	time.Sleep(50 * time.Millisecond)

	conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", portText))
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(500*time.Millisecond)))
	_, readErr := conn.Read(make([]byte, 1))
	assert.Error(t, readErr)
}

func startProtobufServer(t *testing.T) (*db.Database, net.Conn, *tcpapi.ProtobufFrameReader) {
	t.Helper()
	database, _, conn, reader := startProtobufServerWithConfig(t, tcpapi.TCPServerConfig{})
	return database, conn, reader
}

func startProtobufServerWithConfig(t *testing.T, config tcpapi.TCPServerConfig) (*db.Database, *tcpapi.TCPServer, net.Conn, *tcpapi.ProtobufFrameReader) {
	t.Helper()
	databaseServer, err := dbserver.Open(db.Options{DataDir: t.TempDir(), MemTableSize: 64 * 1024 * 1024})
	require.NoError(t, err)
	t.Cleanup(func() { _ = databaseServer.Close() })
	lease, err := databaseServer.AcquireDatabase("default")
	require.NoError(t, err)
	t.Cleanup(lease.Release)
	database := lease.Database
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	server := tcpapi.NewTCPServer(bootstrap.NewDatabaseServiceResolver(databaseServer), config, nil)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Stop() })

	conn, err := net.Dial("tcp", listener.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	reader := tcpapi.NewProtobufFrameReader(conn)
	handshake := exchange(t, conn, reader, envelope(1, &protocolv1.Envelope{
		Body: &protocolv1.Envelope_HandshakeRequest{HandshakeRequest: &protocolv1.HandshakeRequest{ClientName: "go-integration"}},
	}))
	require.NotNil(t, handshake.GetHandshakeResponse())
	require.False(t, handshake.GetHandshakeResponse().GetAuthRequired())
	return database, server, conn, reader
}

func startAuthenticatedProtobufServer(t *testing.T) (*db.Database, net.Conn, *tcpapi.ProtobufFrameReader) {
	t.Helper()
	databaseServer, err := dbserver.OpenWithOptions(db.Options{
		DataDir: t.TempDir(), MemTableSize: 64 * 1024 * 1024,
	}, dbserver.ServerOptions{AuthEnabled: true})
	require.NoError(t, err)
	t.Cleanup(func() { _ = databaseServer.Close() })
	lease, err := databaseServer.AcquireDatabase("default")
	require.NoError(t, err)
	t.Cleanup(lease.Release)
	database := lease.Database
	accountAuth, err := databaseServer.AccountAuth()
	require.NoError(t, err)
	writer, err := accountAuth.CreateUser(context.Background(), "integration-writer", "integration-writer-password", false)
	require.NoError(t, err)
	require.NoError(t, accountAuth.SetDatabasePermission(context.Background(), writer.ID, "default", auth.RoleWrite))

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	server := tcpapi.NewTCPServer(bootstrap.NewDatabaseServiceResolver(databaseServer), tcpapi.TCPServerConfig{}, nil)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Stop() })

	conn, err := net.Dial("tcp", listener.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	reader := tcpapi.NewProtobufFrameReader(conn)
	handshake := exchange(t, conn, reader, envelope(1, &protocolv1.Envelope{
		Body: &protocolv1.Envelope_HandshakeRequest{HandshakeRequest: &protocolv1.HandshakeRequest{ClientName: "auth-integration"}},
	}))
	require.True(t, handshake.GetHandshakeResponse().GetAuthRequired())
	accessToken, _, err := accountAuth.Login(context.Background(), "integration-writer", "integration-writer-password")
	require.NoError(t, err)
	authResponse := exchange(t, conn, reader, envelope(2, &protocolv1.Envelope{
		Body: &protocolv1.Envelope_AuthRequest{AuthRequest: &protocolv1.AuthRequest{
			AccessToken: accessToken,
		}},
	}))
	require.True(t, authResponse.GetAuthResponse().GetAuthenticated())
	require.Equal(t, string(auth.RoleWrite), authResponse.GetAuthResponse().GetRole())
	return database, conn, reader
}

func exchange(t *testing.T, conn net.Conn, reader *tcpapi.ProtobufFrameReader, request *protocolv1.Envelope) *protocolv1.Envelope {
	t.Helper()
	require.NoError(t, tcpapi.WriteProtobufEnvelope(conn, request))
	response, err := reader.ReadEnvelope()
	require.NoError(t, err)
	require.Nil(t, response.GetErrorResponse(), "server error: %s", response.GetErrorResponse().GetMessage())
	require.Equal(t, request.GetRequestId(), response.GetRequestId())
	require.Equal(t, request.GetDatabaseId(), response.GetDatabaseId())
	return response
}

func envelope(requestID uint64, value *protocolv1.Envelope) *protocolv1.Envelope {
	value.ProtocolVersion = tcpapi.ProtobufProtocolVersion
	value.RequestId = requestID
	value.DatabaseId = "default"
	return value
}

func putFloat32(target []byte, value float32) {
	binary.LittleEndian.PutUint32(target, math.Float32bits(value))
}

func rawEDBFrame(payload []byte) []byte {
	frame := make([]byte, 3+4+len(payload)+4)
	copy(frame, "EDB")
	binary.LittleEndian.PutUint32(frame[3:7], uint32(len(payload)))
	copy(frame[7:], payload)
	checksumEnd := 7 + len(payload)
	binary.LittleEndian.PutUint32(frame[checksumEnd:], crc32.Checksum(frame[:checksumEnd], crc32.MakeTable(crc32.Castagnoli)))
	return frame
}

func TestIndexedPagePreservesSparsePositions(t *testing.T) {
	db, conn, reader := startProtobufServer(t)
	id := "sparse"
	ctx := context.Background()
	require.NoError(t, db.CreateStudy(ctx, &domain.Study{StudyID: id, Name: id, Channels: []domain.ChannelDef{{Label: "C", SampleRate: 10, DataType: domain.DataTypeADC_RAW_INT16}}}))
	for _, start := range []uint64{0, 5} {
		_, err := db.WriteContinuousBatch(ctx, id, 0, start, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: []int16{1, 2}})
		require.NoError(t, err)
	}
	details := exchange(t, conn, reader, envelope(11, &protocolv1.Envelope{Body: &protocolv1.Envelope_GetStudyRequest{GetStudyRequest: &protocolv1.GetStudyRequest{StudyId: id, IncludeCoverage: true}}})).GetGetStudyResponse()
	require.NotEmpty(t, details.GetTransferToken())
	study := details.GetStudy()
	require.Len(t, study.GetChannels(), 1)
	ch := study.Channels[0]
	require.Equal(t, uint64(7), ch.GetEndIndexExclusive())
	require.Equal(t, uint64(4), ch.ValidCount)
	require.Len(t, ch.Spans, 2)
	for i, start := range []uint64{0, 2, 5} {
		page := exchange(t, conn, reader, envelope(uint64(12+i), &protocolv1.Envelope{Body: &protocolv1.Envelope_ReadBatchRequest{ReadBatchRequest: &protocolv1.ReadBatchRequest{StudyId: id, DataType: protocolv1.DataType_DATA_TYPE_INT16, StartIndex: start, SampleCount: []uint32{7, 3, 2}[i], Indexed: true, EndIndexExclusive: ch.EndIndexExclusive}}})).GetReadBatchResponse()
		require.NotNil(t, page)
		require.Equal(t, []uint64{7, 5, 7}[i], page.NextIndex)
		require.Equal(t, i != 1, page.Done)
		require.Equal(t, []uint32{4, 0, 2}[i], page.SampleCount)
		require.Len(t, page.Spans, []int{2, 0, 1}[i])
	}
}

func TestEventPagesRejectChangedStudy(t *testing.T) {
	_, conn, reader := startProtobufServer(t)
	created := exchange(t, conn, reader, envelope(10, &protocolv1.Envelope{Body: &protocolv1.Envelope_CreateStudyRequest{
		CreateStudyRequest: &protocolv1.CreateStudyRequest{Name: "event pages", Channels: []*protocolv1.ChannelDefinition{{ChannelId: 0, Label: "F3", SampleRate: 10, DataType: protocolv1.DataType_DATA_TYPE_INT16}}},
	}}))
	id := created.GetCreateStudyResponse().GetStudy().GetStudyId()
	write := func(requestID uint64) {
		exchange(t, conn, reader, envelope(requestID, &protocolv1.Envelope{Body: &protocolv1.Envelope_WriteEventsRequest{WriteEventsRequest: &protocolv1.WriteEventsRequest{
			StudyId: id, Events: []*protocolv1.Event{{Type: "marker", Code: "first", OnsetUs: 12}, {Type: "marker", Code: "second", OnsetUs: 12}},
		}}}))
	}
	read := func(requestID, offset uint64, token string) *protocolv1.Envelope {
		return envelope(requestID, &protocolv1.Envelope{Body: &protocolv1.Envelope_ReadEventsRequest{ReadEventsRequest: &protocolv1.ReadEventsRequest{
			StudyId: id, PageSize: 1, Offset: offset, TransferToken: token,
		}}})
	}
	write(11)
	first := exchange(t, conn, reader, read(12, 0, "")).GetReadEventsResponse()
	require.NotEmpty(t, first.TransferToken)
	require.EqualValues(t, 1, first.NextOffset)
	require.Len(t, first.Events, 1)
	require.Equal(t, "first", first.Events[0].Code)
	last := exchange(t, conn, reader, read(13, first.NextOffset, first.TransferToken)).GetReadEventsResponse()
	require.Zero(t, last.NextOffset)
	require.Len(t, last.Events, 1)
	require.Equal(t, "second", last.Events[0].Code)
	write(14)
	require.NoError(t, tcpapi.WriteProtobufEnvelope(conn, read(15, first.NextOffset, first.TransferToken)))
	resp, err := reader.ReadEnvelope()
	require.NoError(t, err)
	require.Contains(t, resp.GetErrorResponse().GetMessage(), "study changed")
}
