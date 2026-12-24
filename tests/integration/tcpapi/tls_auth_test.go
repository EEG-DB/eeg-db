package tcpapi_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/EEG-DB/eeg-db/internal/bootstrap"
	protocolv1 "github.com/EEG-DB/eeg-db/proto/gen/go/eegdb/v1"
	"github.com/EEG-DB/eeg-db/internal/transport/tcpapi"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	dbserver "github.com/EEG-DB/eeg-db/pkg/server"
	db "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/stretchr/testify/require"
)

func TestTLSTCPGlobalAccountAuthorization(t *testing.T) {
	certFile, keyFile, roots := writeTestCertificate(t)
	databaseServer, err := dbserver.OpenWithOptions(db.Options{DataDir: t.TempDir()}, dbserver.ServerOptions{
		AuthEnabled: true, AuthTokenTTL: time.Minute,
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	require.NoError(t, databaseServer.CreateDatabase("lab"))
	accountAuth, err := databaseServer.AccountAuth()
	require.NoError(t, err)
	_, err = accountAuth.CreateUser(context.Background(), "global-admin", "global-admin-password", true)
	require.NoError(t, err)
	adminToken, _, err := accountAuth.Login(context.Background(), "global-admin", "global-admin-password")
	require.NoError(t, err)
	writer, err := accountAuth.CreateUser(context.Background(), "global-writer", "global-writer-password", false)
	require.NoError(t, err)
	require.NoError(t, accountAuth.SetDatabasePermission(context.Background(), writer.ID, "default", auth.RoleWrite))
	require.NoError(t, accountAuth.SetDatabasePermission(context.Background(), writer.ID, "lab", auth.RoleRead))
	writerToken, _, err := accountAuth.Login(context.Background(), "global-writer", "global-writer-password")
	require.NoError(t, err)
	_, err = accountAuth.CreateUser(context.Background(), "no-access-user", "no-access-password", false)
	require.NoError(t, err)
	noAccessToken, _, err := accountAuth.Login(context.Background(), "no-access-user", "no-access-password")
	require.NoError(t, err)

	probe, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := probe.Addr().(*net.TCPAddr).Port
	require.NoError(t, probe.Close())
	server := tcpapi.NewTCPServer(bootstrap.NewDatabaseServiceResolver(databaseServer), tcpapi.TCPServerConfig{
		TLSCertFile: certFile, TLSKeyFile: keyFile,
	}, nil)
	result := make(chan error, 1)
	go func() { result <- server.Start(port) }()
	t.Cleanup(func() {
		require.NoError(t, server.Stop())
		<-result
	})

	dial := func() *tls.Conn {
		t.Helper()
		address := net.JoinHostPort("127.0.0.1", big.NewInt(int64(port)).String())
		var conn *tls.Conn
		for attempt := 0; attempt < 50; attempt++ {
			conn, err = tls.Dial("tcp", address, &tls.Config{RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS12})
			if err == nil {
				return conn
			}
			time.Sleep(10 * time.Millisecond)
		}
		require.NoError(t, err)
		return nil
	}

	catalog := func(token string, valid bool, names ...string) {
		t.Helper()
		conn := dial()
		defer conn.Close()
		reader := tcpapi.NewProtobufFrameReader(conn)
		hello := envelope(1, &protocolv1.Envelope{Body: &protocolv1.Envelope_HandshakeRequest{
			HandshakeRequest: &protocolv1.HandshakeRequest{ClientName: "catalog-test", CatalogOnly: true},
		}})
		hello.DatabaseId = ""
		reply := exchange(t, conn, reader, hello).GetHandshakeResponse()
		require.True(t, reply.GetAuthRequired())
		require.Empty(t, reply.GetDatabases())
		login := envelope(2, &protocolv1.Envelope{Body: &protocolv1.Envelope_AuthRequest{
			AuthRequest: &protocolv1.AuthRequest{AccessToken: token},
		}})
		login.DatabaseId = ""
		result := exchange(t, conn, reader, login).GetAuthResponse()
		require.Equal(t, valid, result.GetAuthenticated())
		require.ElementsMatch(t, names, result.GetDatabases())
	}
	catalog("invalid", false)
	catalog(noAccessToken, true)
	catalog(writerToken, true, "default", "lab")
	require.NoError(t, accountAuth.RevokeDatabasePermission(context.Background(), writer.ID, "default"))
	catalog(writerToken, true, "lab")
	require.NoError(t, accountAuth.SetDatabasePermission(context.Background(), writer.ID, "default", auth.RoleWrite))

	for _, scenario := range []struct {
		databaseID    string
		accessToken   string
		authenticated bool
		role          string
	}{
		{databaseID: "default", accessToken: writerToken, authenticated: true, role: "write"},
		{databaseID: "lab", accessToken: writerToken, authenticated: true, role: "read"},
		{databaseID: "lab", accessToken: adminToken, authenticated: true, role: "admin"},
		{databaseID: "lab", accessToken: noAccessToken, authenticated: false},
		{databaseID: "lab", accessToken: "invalid", authenticated: false},
	} {
		conn := dial()
		reader := tcpapi.NewProtobufFrameReader(conn)
		handshake := envelope(1, &protocolv1.Envelope{Body: &protocolv1.Envelope_HandshakeRequest{HandshakeRequest: &protocolv1.HandshakeRequest{ClientName: "tls-test"}}})
		handshake.DatabaseId = scenario.databaseID
		require.NoError(t, tcpapi.WriteProtobufEnvelope(conn, handshake))
		response, err := reader.ReadEnvelope()
		require.NoError(t, err)
		require.True(t, response.GetHandshakeResponse().GetAuthRequired())
		authRequest := envelope(2, &protocolv1.Envelope{Body: &protocolv1.Envelope_AuthRequest{AuthRequest: &protocolv1.AuthRequest{AccessToken: scenario.accessToken}}})
		authRequest.DatabaseId = scenario.databaseID
		require.NoError(t, tcpapi.WriteProtobufEnvelope(conn, authRequest))
		response, err = reader.ReadEnvelope()
		require.NoError(t, err)
		require.Equal(t, scenario.authenticated, response.GetAuthResponse().GetAuthenticated())
		require.Equal(t, scenario.role, response.GetAuthResponse().GetRole())
		require.NoError(t, conn.Close())
	}

	conn := dial()
	reader := tcpapi.NewProtobufFrameReader(conn)
	handshake := envelope(10, &protocolv1.Envelope{Body: &protocolv1.Envelope_HandshakeRequest{HandshakeRequest: &protocolv1.HandshakeRequest{ClientName: "permission-revoke-test"}}})
	handshake.DatabaseId = "lab"
	require.NoError(t, tcpapi.WriteProtobufEnvelope(conn, handshake))
	_, err = reader.ReadEnvelope()
	require.NoError(t, err)
	authRequest := envelope(11, &protocolv1.Envelope{Body: &protocolv1.Envelope_AuthRequest{AuthRequest: &protocolv1.AuthRequest{AccessToken: writerToken}}})
	authRequest.DatabaseId = "lab"
	require.NoError(t, tcpapi.WriteProtobufEnvelope(conn, authRequest))
	authResponse, err := reader.ReadEnvelope()
	require.NoError(t, err)
	require.True(t, authResponse.GetAuthResponse().GetAuthenticated())
	require.NoError(t, accountAuth.RevokeDatabasePermission(context.Background(), writer.ID, "lab"))
	listRequest := envelope(12, &protocolv1.Envelope{Body: &protocolv1.Envelope_ListStudiesRequest{ListStudiesRequest: &protocolv1.ListStudiesRequest{}}})
	listRequest.DatabaseId = "lab"
	require.NoError(t, tcpapi.WriteProtobufEnvelope(conn, listRequest))
	response, err := reader.ReadEnvelope()
	require.NoError(t, err)
	require.Equal(t, protocolv1.ErrorCode_ERROR_CODE_FORBIDDEN, response.GetErrorResponse().GetCode())
	require.NoError(t, conn.Close())
}

func writeTestCertificate(t *testing.T) (string, string, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:    []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	dir := t.TempDir()
	certFile, keyFile := filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")
	require.NoError(t, os.WriteFile(certFile, certPEM, 0o600))
	require.NoError(t, os.WriteFile(keyFile, keyPEM, 0o600))
	roots := x509.NewCertPool()
	require.True(t, roots.AppendCertsFromPEM(certPEM))
	return certFile, keyFile, roots
}

func TestTLSIdleTimeoutIsPerConnection(t *testing.T) {
	const idle = 1200 * time.Millisecond
	ctx := context.Background()
	srv, err := dbserver.OpenWithOptions(db.Options{DataDir: t.TempDir()}, dbserver.ServerOptions{
		AuthEnabled: true, SessionIdleTimeout: idle,
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, srv.Close()) })
	accounts, err := srv.AccountAuth()
	require.NoError(t, err)
	user, err := accounts.CreateUser(ctx, "idle-admin", "correct-password", true)
	require.NoError(t, err)
	certFile, keyFile, roots := writeTestCertificate(t)
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	require.NoError(t, err)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	require.NoError(t, err)
	server := tcpapi.NewTCPServer(bootstrap.NewDatabaseServiceResolver(srv), tcpapi.TCPServerConfig{ReadTimeout: 200 * time.Millisecond}, nil)
	stopped := make(chan error, 1)
	go func() { stopped <- server.Serve(ln) }()
	t.Cleanup(func() {
		require.NoError(t, server.Stop())
		require.NoError(t, <-stopped)
	})
	token, claims, err := accounts.Login(ctx, user.Username, "correct-password")
	require.NoError(t, err)
	connect := func() (*tls.Conn, *tcpapi.ProtobufFrameReader) {
		t.Helper()
		conn, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS12})
		require.NoError(t, err)
		t.Cleanup(func() { conn.Close() })
		require.NoError(t, conn.SetDeadline(time.Now().Add(5*time.Second)))
		reader := tcpapi.NewProtobufFrameReader(conn)
		require.NoError(t, tcpapi.WriteProtobufEnvelope(conn, envelope(1, &protocolv1.Envelope{Body: &protocolv1.Envelope_HandshakeRequest{HandshakeRequest: &protocolv1.HandshakeRequest{ClientName: "idle-test"}}})))
		_, err = reader.ReadEnvelope()
		require.NoError(t, err)
		require.NoError(t, tcpapi.WriteProtobufEnvelope(conn, envelope(2, &protocolv1.Envelope{Body: &protocolv1.Envelope_AuthRequest{AuthRequest: &protocolv1.AuthRequest{AccessToken: token}}})))
		response, err := reader.ReadEnvelope()
		require.NoError(t, err)
		require.True(t, response.GetAuthResponse().GetAuthenticated())
		return conn, reader
	}
	_, inactive := connect()
	active, reader := connect()
	created := exchange(t, active, reader, envelope(3, &protocolv1.Envelope{
		Body: &protocolv1.Envelope_CreateStudyRequest{CreateStudyRequest: &protocolv1.CreateStudyRequest{
			Name: "continuous upload", Channels: []*protocolv1.ChannelDefinition{
				{Label: "F3", SampleRate: 100, DataType: protocolv1.DataType_DATA_TYPE_INT16},
			},
		}},
	}))
	studyID := created.GetCreateStudyResponse().GetStudy().GetStudyId()
	require.NotEmpty(t, studyID)
	for i := uint64(0); i < 4; i++ {
		time.Sleep(idle / 3)
		response := exchange(t, active, reader, envelope(4+i, &protocolv1.Envelope{
			Body: &protocolv1.Envelope_WriteBatchRequest{WriteBatchRequest: &protocolv1.WriteBatchRequest{
				StudyId: studyID, DataType: protocolv1.DataType_DATA_TYPE_INT16,
				StartIndex: i, SampleCount: 1, SamplesLe: []byte{byte(i), 0},
			}},
		}))
		require.Equal(t, uint32(1), response.GetWriteBatchResponse().GetWritten())
	}
	read := exchange(t, active, reader, envelope(8, &protocolv1.Envelope{
		Body: &protocolv1.Envelope_ReadBatchRequest{ReadBatchRequest: &protocolv1.ReadBatchRequest{
			StudyId: studyID, DataType: protocolv1.DataType_DATA_TYPE_INT16, SampleCount: 4,
		}},
	}))
	require.Equal(t, []byte{0, 0, 1, 0, 2, 0, 3, 0}, read.GetReadBatchResponse().GetSamplesLe())
	_, err = inactive.ReadEnvelope()
	require.ErrorIs(t, err, io.EOF)
	require.NoError(t, accounts.RevokeSession(ctx, claims.SessionID))
	request := envelope(9, &protocolv1.Envelope{Body: &protocolv1.Envelope_ListStudiesRequest{ListStudiesRequest: &protocolv1.ListStudiesRequest{}}})
	require.NoError(t, tcpapi.WriteProtobufEnvelope(active, request))
	response, err := reader.ReadEnvelope()
	require.NoError(t, err)
	require.Equal(t, protocolv1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, response.GetErrorResponse().GetCode())
}
