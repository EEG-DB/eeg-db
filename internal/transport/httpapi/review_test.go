package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	domain "github.com/EEG-DB/eegdb-storage"
	"github.com/EEG-DB/eeg-db/internal/bootstrap"
	"github.com/EEG-DB/eeg-db/internal/platform"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	dbserver "github.com/EEG-DB/eeg-db/pkg/server"
	"github.com/stretchr/testify/require"
)

func TestAnnotationTaskWithDatabaseGrants(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	srv, err := dbserver.OpenWithOptions(domain.Options{DataDir: root}, dbserver.ServerOptions{AuthEnabled: true, AuthTokenTTL: time.Minute})
	require.NoError(t, err)
	defer srv.Close()
	db, err := platform.Open(root)
	require.NoError(t, err)
	defer db.Close()
	accounts, err := srv.AccountAuth()
	require.NoError(t, err)
	tokens := map[string]string{}
	for _, name := range []string{"reviewer", "ann-one", "ann-two", "reader"} {
		password := name + "-123456789-password"
		user, err := accounts.CreateUser(ctx, name, password, name == "reviewer")
		require.NoError(t, err)
		if !user.IsAdmin {
			role := auth.RoleWrite
			if name == "reader" {
				role = auth.RoleRead
			}
			require.NoError(t, accounts.SetDatabasePermission(ctx, user.ID, "default", role))
		}
		token, _, err := accounts.Login(ctx, name, password)
		require.NoError(t, err)
		tokens[name] = token
	}
	resolver := bootstrap.NewDatabaseServiceResolver(srv)
	defer resolver.Close()
	handler := NewHTTPServer(resolver, HTTPServerConfig{PlatformDB: db}, nil).Handler()
	call := func(name, method, path, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tokens[name])
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	const studies = "/api/v1/databases/default/studies"
	var study StudyResponse
	require.NoError(t, json.Unmarshal([]byte(call("reviewer", "POST", studies, `{"name":"test","channels":[]}`, 201)), &study))
	scope := studies + "/" + study.StudyID
	base := scope + "/annotation-tasks"
	for _, invalid := range []string{`["ann-one"]`, `["ann-one","reader"]`, `["ann-one","unknown"]`, `["ann-one","reviewer"]`, `["ann-one","ann-one"]`} {
		call("reviewer", "POST", base, `{"name":"mark","annotators":`+invalid+`}`, 400)
	}
	var task platform.ReviewTask
	require.NoError(t, json.Unmarshal([]byte(call("reviewer", "POST", base, `{"name":"mark","annotators":["ann-one","ann-two"]}`, 201)), &task))
	path := base + "/" + task.ID
	require.Equal(t, "collecting", task.Status)
	call("reader", "GET", path, "", 404)
	require.JSONEq(t, `{"tasks":[]}`, call("reader", "GET", base, "", 200))
	require.Contains(t, call("ann-one", "GET", base, "", 200), task.ID)
	const first = `{"labels":[{"label":"first-vote","start_us":0,"end_us":2000}]}`
	const decision = `{"note":"manual decision","labels":[{"label":"final","start_us":0,"end_us":1500}]}`
	call("ann-one", "POST", path+"/submit", first, 201)
	call("ann-one", "POST", path+"/submit", first, 409)
	call("reviewer", "POST", path+"/submit", first, 409)
	call("reviewer", "POST", path+"/review", decision, 409)
	require.NotContains(t, call("reviewer", "GET", path, "", 200), "first-vote")
	require.NotContains(t, call("ann-two", "GET", path, "", 200), "ann-one")
	call("ann-two", "POST", path+"/submit", `{"labels":[]}`, 201)
	require.NotContains(t, call("ann-two", "GET", path, "", 200), "first-vote")
	require.Contains(t, call("reviewer", "GET", path, "", 200), "first-vote")
	call("reviewer", "POST", path+"/publish", "", 409)
	call("ann-two", "POST", path+"/review", decision, 409)
	call("reviewer", "POST", path+"/review", `{"labels":[]}`, 400)
	call("reviewer", "POST", path+"/review", decision, 200)
	call("reviewer", "POST", path+"/review", decision, 409)
	require.NotContains(t, call("ann-two", "GET", path, "", 200), "manual decision")
	require.JSONEq(t, `{"versions":[]}`, call("ann-one", "GET", scope+"/annotation-sets", "", 200))
	call("ann-one", "POST", path+"/publish", "", 409)
	var v platform.AnnotationVersion
	require.NoError(t, json.Unmarshal([]byte(call("reviewer", "POST", path+"/publish", "", 201)), &v))
	require.NotEmpty(t, v.PublishedAt)
	call("reviewer", "POST", path+"/publish", "", 409)
	setPath := scope + "/annotation-sets/" + v.SetID
	require.Contains(t, call("reader", "GET", setPath+"?revision=1", "", 200), "final")
	call("reviewer", "POST", setPath+"/revisions", `{"base_revision":1,"labels":[]}`, 409)
	visible := call("ann-two", "GET", path, "", 200)
	require.Contains(t, visible, v.SetID)
	require.NotContains(t, visible, "first-vote")
}
