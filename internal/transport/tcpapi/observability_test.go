package tcpapi

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/EEG-DB/eeg-db/pkg/logging"
	"github.com/stretchr/testify/require"
)

func TestTCPAccessLogCanUseSeparateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "access.log")
	logFiles, err := logging.NewManager(logging.Config{
		AccessEnabled: true,
		AccessPath:    path,
	})
	require.NoError(t, err)
	server := NewTCPServer(nil, TCPServerConfig{
		AccessLogEnabled: true,
	}, logFiles.AccessLogger("tcp.access"))

	server.logProtobufRequest(
		"connection-1",
		1,
		"default",
		"127.0.0.1:1234",
		"test-client",
		"write_batch",
		3,
		"handled",
		time.Now(),
	)
	require.NoError(t, server.Stop())
	require.NoError(t, logFiles.Close())

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(data), `msg="tcp access"`)
	require.Contains(t, string(data), "component=tcp.access")
	require.Contains(t, string(data), "connection_id=connection-1")
	require.Contains(t, string(data), "request_id=1")
	require.Contains(t, string(data), "database_id=default")
	require.Contains(t, string(data), "message=write_batch")
	require.Contains(t, string(data), "payload_bytes=3")
}
