package tcpapi_test

import (
	"context"
	"crypto/tls"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	db "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/EEG-DB/eeg-db/internal/bootstrap"
	"github.com/EEG-DB/eeg-db/internal/transport/tcpapi"
	dbserver "github.com/EEG-DB/eeg-db/pkg/server"
	"github.com/stretchr/testify/require"
)

// TestPythonReleaseCodec exercises the native library selected by the Python
// packaging job against the server's pinned encoder over an isolated TLS socket.
func TestPythonReleaseCodec(t *testing.T) {
	dir := os.Getenv("EEGDB_CLIENT_DIR")
	if dir == "" {
		t.Skip("set EEGDB_CLIENT_DIR to the Python client checkout")
	}
	require.NotEmpty(t, os.Getenv("EEGDB_CODEC_LIB"))
	python := os.Getenv("EEGDB_TEST_PYTHON")
	if python == "" {
		python = "python"
	}
	server, err := dbserver.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	defer server.Close()
	tlsServer := httptest.NewTLSServer(nil)
	defer tlsServer.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	tcp := tcpapi.NewTCPServer(bootstrap.NewDatabaseServiceResolver(server), tcpapi.TCPServerConfig{}, nil)
	go func() { _ = tcp.Serve(tls.NewListener(listener, tlsServer.TLS.Clone())) }()
	defer tcp.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, "-m", "pytest", "-q", "tests/test_transfer_integration.py::test_release_codec_roundtrip")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "EEGDB_MEG_TEST_TCP_PORT="+strconv.Itoa(listener.Addr().(*net.TCPAddr).Port))
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	t.Logf("%s", output)
}
