package db

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/eegdb/eegdb/pkg/audit"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRuntimeAuditAlwaysIncludesDatabaseID(t *testing.T) {
	var output bytes.Buffer
	database, err := Open(Options{
		DataDir:     t.TempDir(),
		DatabaseID:  "lab",
		AuditLogger: audit.NewLogger(&output),
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })

	require.NoError(t, database.CreateStudy(context.Background(), &domain.Study{Name: "audited"}))

	var record audit.Record
	require.NoError(t, json.Unmarshal(bytes.TrimSpace(output.Bytes()), &record))
	assert.Equal(t, "lab", record.Detail["database_id"])
}
