package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	storage "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/EEG-DB/eeg-db/internal/application"
	"github.com/EEG-DB/eeg-db/internal/bootstrap"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	dbserver "github.com/EEG-DB/eeg-db/pkg/server"
	"github.com/stretchr/testify/require"
)

func TestDuplicateCheckUsesReadPermissionAndDatabaseScope(t *testing.T) {
	ctx := context.Background()
	server, err := dbserver.OpenWithOptions(storage.Options{DataDir: t.TempDir()}, dbserver.ServerOptions{
		AuthEnabled: true, AuthTokenTTL: time.Minute,
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, server.Close()) })
	require.NoError(t, server.CreateDatabase("private"))
	accounts, err := server.AccountAuth()
	require.NoError(t, err)
	reader, err := accounts.CreateUser(ctx, "reader", "reader-password", false)
	require.NoError(t, err)
	require.NoError(t, accounts.SetDatabasePermission(ctx, reader.ID, "default", auth.RoleRead))
	token, _, err := accounts.Login(ctx, "reader", "reader-password")
	require.NoError(t, err)
	lease, err := server.AcquireDatabase("default")
	require.NoError(t, err)
	defer lease.Release()
	for _, id := range []string{"a", "b"} {
		require.NoError(t, lease.Database.CreateStudy(ctx, &storage.Study{
			StudyID: id, PatientID: "sensitive", Channels: []storage.ChannelDef{{SampleRate: 256}},
			SourceFile: &storage.SourceFileMetadata{SHA256: strings.Repeat("aa", 32)},
		}))
		require.NoError(t, lease.Database.WriteSample(ctx, id, 0, 0, 17))
	}
	resolver := bootstrap.NewDatabaseServiceResolver(server)
	t.Cleanup(func() { require.NoError(t, resolver.Close()) })
	api := NewHTTPServer(resolver, HTTPServerConfig{MaxReadSamples: 2}, nil)
	check := func(database, credential, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "https://localhost/api/v1/databases/"+database+"/duplicates/check", strings.NewReader(body))
		if credential != "" {
			r.Header.Set("Authorization", "Bearer "+credential)
		}
		w := httptest.NewRecorder()
		api.Handler().ServeHTTP(w, r)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	const input = `{"study_ids":["a","b"]}`
	check("default", "", input, http.StatusUnauthorized)
	check("private", token, input, http.StatusForbidden)
	check("default", token, `{"study_ids":["missing"]}`, http.StatusNotFound)
	check("default", token, `{"study_ids":["a"],"mode":"subject"}`, http.StatusBadRequest)
	check("default", token, `{"study_ids":["a"],"database":"private"}`, http.StatusBadRequest)
	check("default", token, `{"study_ids":[]}`, http.StatusBadRequest)
	raw := check("default", token, input, http.StatusOK)
	require.NotContains(t, raw, "sensitive")
	require.NotContains(t, raw, "token")
	var report application.DuplicateReport
	require.NoError(t, json.Unmarshal([]byte(raw), &report))
	require.Len(t, report.FileDuplicates, 1)
	require.Len(t, report.SignalDuplicates, 1)
	require.NoError(t, lease.Database.WriteSample(ctx, "b", 0, 1, 18))
	check("default", token, input, http.StatusRequestEntityTooLarge)
	check("default", token, `{"study_ids":["a","b"],"mode":"file"}`, http.StatusOK)
}
