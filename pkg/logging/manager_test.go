package logging

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestManagerOwnsAccessAndAuditFiles(t *testing.T) {
	dir := t.TempDir()
	accessPath := filepath.Join(dir, "logs", "access.log")
	auditPath := filepath.Join(dir, "audit.log")
	manager, err := NewManager(Config{
		Format:          "text",
		AccessEnabled:   true,
		AccessPath:      accessPath,
		AuditEnabled:    true,
		AuditPath:       auditPath,
		AuditMaxSizeMB:  1,
		AuditMaxBackups: 2,
	})
	require.NoError(t, err)

	manager.AccessLogger("http.access").Info("http access", "path", "/health")
	manager.AuditLogger().Log("read", "study-1", nil)
	require.NoError(t, manager.Close())

	accessData, err := os.ReadFile(accessPath)
	require.NoError(t, err)
	require.Contains(t, string(accessData), `msg="http access"`)

	auditData, err := os.ReadFile(auditPath)
	require.NoError(t, err)
	require.Contains(t, string(auditData), `"action":"read"`)
}

func TestManagerRotatesAuditFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	manager, err := NewManager(Config{
		AuditEnabled:    true,
		AuditPath:       path,
		AuditMaxSizeMB:  1,
		AuditMaxBackups: 2,
	})
	require.NoError(t, err)

	detail := map[string]interface{}{"payload": strings.Repeat("x", 700*1024)}
	manager.AuditLogger().Log("first", "study-1", detail)
	manager.AuditLogger().Log("second", "study-1", detail)
	require.NoError(t, manager.Close())

	current, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(current), `"action":"second"`)
	backup, err := os.ReadFile(path + ".1")
	require.NoError(t, err)
	require.Contains(t, string(backup), `"action":"first"`)
}

func TestManagerRejectsSharedAccessAndAuditPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "combined.log")
	_, err := NewManager(Config{
		AccessEnabled: true,
		AccessPath:    path,
		AuditEnabled:  true,
		AuditPath:     path,
	})
	require.Error(t, err)
}
