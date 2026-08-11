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
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eegdb/eegdb/internal/bootstrap"
	protocolv1 "github.com/eegdb/eegdb/internal/gen/eegdb/v1"
	"github.com/eegdb/eegdb/internal/transport/tcpapi"
	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/db"
	dbserver "github.com/eegdb/eegdb/pkg/server"
	"github.com/stretchr/testify/require"
)

func TestTLSTCPRoleScopeAuthorization(t *testing.T) {
	certFile, keyFile, roots := writeTestCertificate(t)
	databaseServer, err := dbserver.Open(db.Options{
		DataDir: t.TempDir(), AuthEnabled: true, AuthTokenTTL: time.Minute,
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	require.NoError(t, databaseServer.CreateDatabase("lab"))
	processAuth, err := databaseServer.ProcessAuth()
	require.NoError(t, err)
	_, err = processAuth.CreateUser(context.Background(), "process-admin", "process-admin-password", auth.RoleAdmin)
	require.NoError(t, err)
	processAdminToken, _, err := processAuth.Login(context.Background(), "process-admin", "process-admin-password")
	require.NoError(t, err)
	lease, err := databaseServer.AcquireDatabase("default")
	require.NoError(t, err)
	_, err = lease.Database.Runtime().Auth().CreateUser(context.Background(), "tcp-writer", "tcp-writer-password", auth.RoleWrite)
	require.NoError(t, err)
	token, _, err := lease.Database.Runtime().Auth().Login(context.Background(), "tcp-writer", "tcp-writer-password")
	require.NoError(t, err)
	_, err = lease.Database.Runtime().Auth().CreateUser(context.Background(), "tcp-admin", "tcp-admin-password", auth.RoleAdmin)
	require.NoError(t, err)
	adminToken, _, err := lease.Database.Runtime().Auth().Login(context.Background(), "tcp-admin", "tcp-admin-password")
	require.NoError(t, err)
	lease.Release()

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

	for _, scenario := range []struct {
		databaseID    string
		accessToken   string
		authenticated bool
	}{
		{databaseID: "default", accessToken: token, authenticated: true},
		{databaseID: "lab", accessToken: token, authenticated: false},
		{databaseID: "lab", accessToken: adminToken, authenticated: true},
		{databaseID: "lab", accessToken: processAdminToken, authenticated: true},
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
		require.NoError(t, conn.Close())
	}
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
