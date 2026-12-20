package tcpapi_test

import (
	"crypto/tls"
	"github.com/EEG-DB/eeg-db/internal/bootstrap"
	pb "github.com/EEG-DB/eeg-db/proto/gen/go/eegdb/v1"
	"github.com/EEG-DB/eeg-db/internal/platform"
	"github.com/EEG-DB/eeg-db/internal/transport/tcpapi"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	"github.com/EEG-DB/eeg-db/pkg/server"
	storage "github.com/EEG-DB/eegdb-storage"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"testing"
)

func TestProtobufBlindReview(t *testing.T) {
	root := t.TempDir()
	srv, err := server.OpenWithOptions(storage.Options{DataDir: root}, server.ServerOptions{AuthEnabled: true})
	require.NoError(t, err)
	defer srv.Close()
	catalog, err := platform.Open(root)
	require.NoError(t, err)
	defer catalog.Close()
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
	err = lease.Database.CreateStudy(t.Context(), &storage.Study{StudyID: "record"})
	lease.Release()
	require.NoError(t, err)
	resolver := bootstrap.NewDatabaseServiceResolver(srv)
	defer resolver.Close()
	api := tcpapi.NewTCPServer(resolver, tcpapi.TCPServerConfig{PlatformDB: catalog}, nil)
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
	forbidden(reviewer, &pb.Envelope{Body: &pb.Envelope_PersonRequest{PersonRequest: &pb.PersonRequest{Operation: pb.PersonRequest_LOOKUP, StudyId: "record"}}})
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
	labels := []*pb.AnnotationLabel{{Label: "alpha", StartUs: proto.Int64(0), EndUs: proto.Int64(10)}}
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
}
