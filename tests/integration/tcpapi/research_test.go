package tcpapi_test

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/EEG-DB/eeg-db/internal/bootstrap"
	"github.com/EEG-DB/eeg-db/internal/transport/httpapi"
	"github.com/EEG-DB/eeg-db/internal/transport/tcpapi"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	"github.com/EEG-DB/eeg-db/pkg/server"
	pb "github.com/EEG-DB/eeg-db/proto/gen/go/eegdb/v1"
	storage "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestProtobufBlindReview(t *testing.T) {
	root := t.TempDir()
	srv, err := server.OpenWithOptions(storage.Options{DataDir: root}, server.ServerOptions{AuthEnabled: true})
	require.NoError(t, err)
	defer srv.Close()
	accounts, err := srv.AccountAuth()
	require.NoError(t, err)
	for _, name := range []string{"reviewer", "first", "second", "reader"} {
		u, e := accounts.CreateUser(t.Context(), name, "test-password-"+name, false)
		require.NoError(t, e)
		role := auth.RoleWrite
		if name == "reader" {
			role = auth.RoleRead
		}
		require.NoError(t, accounts.SetDatabasePermission(t.Context(), u.ID, "default", role))
	}
	lease, err := srv.AcquireDatabase("default")
	require.NoError(t, err)
	defer lease.Release()
	db := lease.Database
	ctx := t.Context()
	require.NoError(t, db.CreateStudy(ctx, &storage.Study{StudyID: "record", Channels: []storage.ChannelDef{{ChannelID: 0, Label: "A", SampleRate: 256, DataType: 1}}}))
	const start = 4294967300
	for i, v := range map[uint64]int16{start: 0, start + 1: -2, start + 3: 7} {
		require.NoError(t, db.WriteSample(ctx, "record", 0, i, v))
	}
	_, err = db.People().LinkStudy(ctx, "record", "admin", storage.Identifier{Issuer: "site", Value: "one"})
	require.NoError(t, err)
	resolver := bootstrap.NewDatabaseServiceResolver(srv)
	defer resolver.Close()
	api := tcpapi.NewTCPServer(resolver, tcpapi.TCPServerConfig{MaxReadSamples: 4}, nil)
	cert, key, roots := writeTestCertificate(t)
	pair, err := tls.LoadX509KeyPair(cert, key)
	require.NoError(t, err)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12})
	require.NoError(t, err)
	go api.Serve(ln)
	defer api.Stop()
	type call func(*pb.Envelope) *pb.Envelope
	login := func(name string) call {
		c, e := tls.Dial("tcp", ln.Addr().String(), &tls.Config{RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS12})
		require.NoError(t, e)
		t.Cleanup(func() { c.Close() })
		reader := tcpapi.NewProtobufFrameReader(c)
		var id uint64
		send := func(r *pb.Envelope) *pb.Envelope {
			t.Helper()
			id++
			require.NoError(t, tcpapi.WriteProtobufEnvelope(c, envelope(id, r)))
			v, e := reader.ReadEnvelope()
			require.NoError(t, e)
			require.Equal(t, id, v.RequestId)
			return v
		}
		send(&pb.Envelope{Body: &pb.Envelope_HandshakeRequest{HandshakeRequest: &pb.HandshakeRequest{}}})
		a := send(&pb.Envelope{Body: &pb.Envelope_AuthRequest{AuthRequest: &pb.AuthRequest{Username: name, Password: "test-password-" + name}}}).GetAuthResponse()
		require.NotEmpty(t, a.GetAccessToken())
		return send
	}
	reviewer, first, second, reader := login("reviewer"), login("first"), login("second"), login("reader")
	forbidden := func(c call, r *pb.Envelope) {
		require.Equal(t, pb.ErrorCode_ERROR_CODE_FORBIDDEN, c(r).GetErrorResponse().GetCode())
	}
	lookup := reviewer(&pb.Envelope{Body: &pb.Envelope_PersonRequest{PersonRequest: &pb.PersonRequest{Operation: pb.PersonRequest_LOOKUP, StudyId: "record"}}})
	require.Equal(t, "linked", lookup.GetPersonResponse().GetState())
	require.NotEmpty(t, lookup.GetPersonResponse().GetPersonId())
	forbidden(reader, &pb.Envelope{Body: &pb.Envelope_DatasetRequest{DatasetRequest: &pb.DatasetRequest{Operation: pb.DatasetRequest_FREEZE}}})
	forbidden(reader, &pb.Envelope{Body: &pb.Envelope_AnnotationRequest{AnnotationRequest: &pb.AnnotationRequest{Operation: pb.AnnotationRequest_CREATE}}})
	var task string
	annotation := func(c call, q *pb.AnnotationRequest) *pb.AnnotationResponse {
		t.Helper()
		q.StudyId = "record"
		q.TaskId = task
		v := c(&pb.Envelope{Body: &pb.Envelope_AnnotationRequest{AnnotationRequest: q}})
		require.Nil(t, v.GetErrorResponse())
		return v.GetAnnotationResponse()
	}
	task = annotation(reviewer, &pb.AnnotationRequest{Operation: pb.AnnotationRequest_CREATE_TASK, Name: "blind", Annotators: []string{"first", "second"}}).Task.TaskId
	labels := []*pb.AnnotationLabel{{Label: "alpha", ChannelId: proto.Uint32(0), Confidence: proto.Float64(0), StartUs: proto.Int64(0), EndUs: proto.Int64(10)}}
	annotation(first, &pb.AnnotationRequest{Operation: pb.AnnotationRequest_SUBMIT, Labels: labels})
	pending := annotation(reviewer, &pb.AnnotationRequest{Operation: pb.AnnotationRequest_GET_TASK}).Task
	require.Len(t, pending.Submissions, 2)
	require.Empty(t, pending.Submissions[0].Labels)
	annotation(second, &pb.AnnotationRequest{Operation: pb.AnnotationRequest_SUBMIT, Labels: labels})
	private := annotation(first, &pb.AnnotationRequest{Operation: pb.AnnotationRequest_GET_TASK}).Task
	require.Len(t, private.Submissions, 1)
	require.Equal(t, "first", private.Submissions[0].Annotator)
	annotation(reviewer, &pb.AnnotationRequest{Operation: pb.AnnotationRequest_REVIEW, Labels: labels, Note: "agreed"})
	published := annotation(reviewer, &pb.AnnotationRequest{Operation: pb.AnnotationRequest_PUBLISH_CONSENSUS}).Version
	require.NotEmpty(t, published.PublishedAt)
	require.Equal(t, "alpha", published.Labels[0].Label)

	t.Run("FrozenConsensusParity", func(t *testing.T) {
		freeze := reviewer(&pb.Envelope{Body: &pb.Envelope_DatasetRequest{DatasetRequest: &pb.DatasetRequest{
			Operation: pb.DatasetRequest_FREEZE, Name: "blind", Version: "v1", Members: []*pb.DatasetSelection{{StudyId: "record", Split: "test", SetId: published.SetId, Revision: 1}},
		}}})
		require.Nil(t, freeze.GetErrorResponse())
		snapshot := freeze.GetDatasetResponse().GetDataset().GetSnapshotId()
		require.NotEmpty(t, snapshot)
		require.NoError(t, db.DeleteStudy(ctx, "record"))
		token, _, err := accounts.Login(ctx, "reader", "test-password-reader")
		require.NoError(t, err)
		handler := httpapi.NewHTTPServer(resolver, httpapi.HTTPServerConfig{MaxReadSamples: 4}, nil).Handler()
		httpCall := func(method, path string, body []byte, status int) string {
			t.Helper()
			req := httptest.NewRequest(method, "/api/v1/databases/default/"+path, bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			require.Equal(t, status, w.Code, w.Body.String())
			return w.Body.String()
		}
		manifest, err := db.Manifest(ctx, snapshot)
		require.NoError(t, err)
		raw, err := json.Marshal(manifest)
		require.NoError(t, err)
		require.JSONEq(t, string(raw), httpCall("GET", "datasets/"+snapshot, nil, 200))
		got := reader(&pb.Envelope{Body: &pb.Envelope_DatasetRequest{DatasetRequest: &pb.DatasetRequest{Operation: pb.DatasetRequest_GET, SnapshotId: snapshot}}})
		require.Nil(t, got.GetErrorResponse())
		member := got.GetDatasetResponse().Dataset.Members[0]
		require.Equal(t, manifest.Members[0].SignalSHA, member.SignalSha256)
		require.Equal(t, manifest.Members[0].SubjectID, member.SubjectId)
		require.Equal(t, published.SetId, member.SetId)
		require.True(t, proto.Equal(published.Labels[0], member.Labels[0]))
		require.NotNil(t, member.Labels[0].Confidence)
		require.NotNil(t, member.Labels[0].ChannelId)
		read := func(id string, width uint64, status int, code pb.ErrorCode, expected error) {
			t.Helper()
			lo, hi := uint64(start), start+width
			query := []storage.SignalWindow{{StudyID: "record", Channels: []uint16{0}, IndexStart: &lo, IndexEnd: &hi}}
			local, err := db.ReadWindows(ctx, id, query, 0, 4)
			require.ErrorIs(t, err, expected)
			body, err := json.Marshal(map[string]any{"snapshot_id": id, "windows": query})
			require.NoError(t, err)
			response := httpCall("POST", "windows", body, status)
			tcp := reader(&pb.Envelope{Body: &pb.Envelope_WindowsRequest{WindowsRequest: &pb.WindowsRequest{
				SnapshotId: id, Windows: []*pb.SignalWindow{{StudyId: "record", Channels: []uint32{0}, IdxStart: &lo, IdxEnd: &hi}},
			}}})
			if expected != nil {
				require.Equal(t, code, tcp.GetErrorResponse().GetCode())
				require.Nil(t, tcp.GetWindowsResponse())
				require.NotContains(t, response, root)
				require.NotContains(t, tcp.GetErrorResponse().GetMessage(), root)
				return
			}
			raw, err := json.Marshal(map[string]any{"snapshot_id": id, "windows": local})
			require.NoError(t, err)
			require.JSONEq(t, string(raw), response)
			require.Nil(t, tcp.GetErrorResponse())
			ch := tcp.GetWindowsResponse().Windows[0].Channels[0]
			require.Equal(t, []byte{0, 0, 254, 255, 7, 0}, ch.SamplesLe)
			require.Len(t, ch.Spans, 2)
			for i, span := range local[0].Channels[0].Spans {
				require.Equal(t, span.Start, ch.Spans[i].StartIndex)
				require.EqualValues(t, span.End-span.Start, ch.Spans[i].SampleCount)
			}
		}
		read(snapshot, 4, 200, 0, nil)
		read("", 4, 404, pb.ErrorCode_ERROR_CODE_NOT_FOUND, storage.ErrNotFound)
		read(snapshot, 5, 413, pb.ErrorCode_ERROR_CODE_LIMIT_EXCEEDED, storage.ErrLimitExceeded)
		require.NoError(t, os.Remove(filepath.Join(db.Runtime().DataDir(), "snapshots", member.SignalSha256+".edb")))
		read(snapshot, 4, 409, pb.ErrorCode_ERROR_CODE_CONFLICT, storage.ErrConflict)
	})
}
