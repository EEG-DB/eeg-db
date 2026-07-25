package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRotatingLoggerRotatesBySize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	logger := NewRotatingLogger(path, 1, 2)
	detail := map[string]interface{}{"payload": strings.Repeat("x", 700*1024)}

	logger.Log("first", "study-1", detail)
	logger.Log("second", "study-1", detail)

	current, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(current), `"action":"second"`)

	backup, err := os.ReadFile(path + ".1")
	require.NoError(t, err)
	require.Contains(t, string(backup), `"action":"first"`)
}

func TestAuditRecordIncludesProcessLogID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	NewLogger(path).Log("read", "study-1", nil)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(data), `"log_id":"`)
}
