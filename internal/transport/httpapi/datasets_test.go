package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/EEG-DB/eeg-db/internal/bootstrap"
	"github.com/EEG-DB/eeg-db/internal/platform"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	dbserver "github.com/EEG-DB/eeg-db/pkg/server"
	storage "github.com/EEG-DB/eegdb-storage"
	"github.com/stretchr/testify/require"
)

func TestFrozenDatasetHTTP(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	srv, err := dbserver.OpenWithOptions(storage.Options{DataDir: root}, dbserver.ServerOptions{AuthEnabled: true, AuthTokenTTL: time.Minute})
	require.NoError(t, err)
	defer srv.Close()
	require.NoError(t, srv.CreateDatabase("second"))
	db, err := platform.Open(root)
	require.NoError(t, err)
	defer db.Close()
	archive, err := platform.OpenArchive(db, root)
	require.NoError(t, err)
	defer func() { archive.Close() }()
	accounts, err := srv.AccountAuth()
	require.NoError(t, err)
	tokens := map[string]string{}
	for _, name := range []string{"admin", "reader"} {
		user, err := accounts.CreateUser(ctx, name, "fake-credential-"+name, name == "admin")
		require.NoError(t, err)
		if name == "reader" {
			require.NoError(t, accounts.SetDatabasePermission(ctx, user.ID, "default", auth.RoleRead))
		}
		token, _, err := accounts.Login(ctx, name, "fake-credential-"+name)
		require.NoError(t, err)
		tokens[name] = token
	}
	lease, err := srv.AcquireDatabase("default")
	require.NoError(t, err)
	defer lease.Release()
	live := lease.Database
	for i, id := range []string{"a", "b", "c", "duplicate"} {
		require.NoError(t, live.CreateStudy(ctx, &storage.Study{StudyID: id, PatientID: "private-original", Channels: []storage.ChannelDef{{ChannelID: 1, Label: "C3", DataType: 1, Unit: "uV", SampleRate: 256, PhysicalMin: -100, PhysicalMax: 100, DigitalMin: -32768, DigitalMax: 32767}}}))
		require.NoError(t, live.WriteSample(ctx, id, 1, 0, int16(i%3+9)))
		require.NoError(t, live.WriteSample(ctx, id, 1, 3, 14))
	}
	resolver := bootstrap.NewDatabaseServiceResolver(srv)
	defer resolver.Close()
	start := func() *HTTPServer {
		return NewHTTPServer(resolver, HTTPServerConfig{PlatformDB: db, Archive: archive}, nil)
	}
	api := start()
	call := func(user, method, path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/databases/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+tokens[user])
		w := httptest.NewRecorder()
		api.Handler().ServeHTTP(w, r)
		require.Equal(t, status, w.Code, w.Body.String(), path)
		return w.Body.String()
	}
	admin := func(path, body string, status int) string {
		t.Helper()
		return call("admin", "POST", "default/"+path, body, status)
	}
	var people []string
	call("reader", "POST", "default/studies/a/person", "{}", 403)
	admin("datasets", `{"name":"set","version":"1","members":[{"split":"train","study_id":"a"}]}`, 409)
	require.NoError(t, live.CreateStudy(ctx, &storage.Study{StudyID: "unverified", PatientID: " Unknown "}))
	admin("studies/unverified/person", `{"issuer":"clinic","use_patient_id":true}`, 400)
	for i, id := range []string{"a", "b", "c", "duplicate"} {
		var link platform.PersonLink
		raw := admin("studies/"+id+"/person", fmt.Sprintf(`{"issuer":"lab","identifier":"secret-%d"}`, i/2), 200)
		require.NoError(t, json.Unmarshal([]byte(raw), &link))
		people = append(people, link.PersonID)
	}
	require.Equal(t, people[0], people[1])
	require.NotEqual(t, people[0], people[2])
	admin("studies/duplicate/person/unlink", fmt.Sprintf(`{"person_id":"%s","reason":"typo"}`, people[0]), 409)
	admin("studies/duplicate/person/unlink", fmt.Sprintf(`{"person_id":"%s","reason":"typo"}`, people[2]), 200)
	admin("studies/duplicate/person", `{"issuer":"lab","identifier":"corrected"}`, 200)
	call("admin", "GET", "default/persons/"+people[0]+"/studies", "", 200)
	admin("datasets", `{"name":"set","version":"1","members":[{"split":"train","study_id":"a"},{"split":"train","study_id":"duplicate"}]}`, 409)
	var revision platform.AnnotationVersion
	raw := admin("studies/a/annotation-sets", `{"name":"marks","labels":[{"label":"ok","start_us":0,"end_us":100}]}`, 201)
	require.NoError(t, json.Unmarshal([]byte(raw), &revision))
	body := fmt.Sprintf(`{"name":"set","version":"1","weights":[1,0,1],"members":[{"split":"train","study_id":"a","set_id":"%s","revision":1},{"split":"train","study_id":"b"},{"split":"test","study_id":"c"}]}`, revision.SetID)
	admin("datasets", strings.Replace(body, `"split":"train","study_id":"b"`, `"split":"test","study_id":"b"`, 1), 409)
	admin("datasets", body, 404)
	admin("studies/a/annotation-sets/"+revision.SetID+"/publish", `{"revision":1}`, 200)
	call("reader", "POST", "default/datasets", body, 403)
	raw = admin("datasets", body, 201)
	require.NotContains(t, raw, "secret-")
	require.NotContains(t, raw, "private-original")
	require.NotContains(t, raw, people[0])
	var frozen platform.Dataset
	require.NoError(t, json.Unmarshal([]byte(raw), &frozen))
	require.Len(t, frozen.Members, 3)
	require.Equal(t, frozen.Members[0].Split, frozen.Members[1].Split)
	require.NotEqual(t, frozen.Members[0].Split, frozen.Members[2].Split)
	require.Contains(t, string(frozen.Members[0].Labels), "ok")
	require.EqualValues(t, 4, frozen.Members[0].Channels[0].End)
	admin("datasets", body, 409)
	admin("datasets", strings.Replace(body, `"version":"1"`, `"version":"2"`, 1), 201)
	var n int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM archived_signals").Scan(&n))
	require.Equal(t, 3, n)
	path := "datasets/" + frozen.SnapshotID
	call("admin", "GET", "second/"+path, "", 404)
	require.JSONEq(t, raw, call("reader", "GET", "default/"+path, "", 200))
	require.Contains(t, call("reader", "GET", "default/"+path+"/check", "", 200), `"clear":true`)
	admin("persons/merge", fmt.Sprintf(`{"person_id":"%s","other_id":"%s","reason":"correction"}`, people[0], people[2]), 200)
	require.Contains(t, call("reader", "GET", "default/"+path+"/check", "", 200), `"clear":false`)
	require.NoError(t, live.WriteSample(ctx, "a", 1, 0, 99))
	require.NoError(t, live.DeleteStudy(ctx, "b"))
	require.NoError(t, archive.Close())
	archive, err = platform.OpenArchive(db, root)
	require.NoError(t, err)
	api = start()
	windows := fmt.Sprintf(`{"snapshot_id":"%s","windows":[{"study_id":"a","channels":[1],"idx_start":0,"idx_end":4},{"study_id":"b","channels":[1],"idx_start":0,"idx_end":4}]}`, frozen.SnapshotID)
	call("admin", "POST", "second/windows", windows, 404)
	admin("windows", strings.Replace(windows, `"b"`, `"duplicate"`, 1), 404)
	read := call("reader", "POST", "default/windows", windows, 200)
	require.Contains(t, read, `"samples":[9,14]`)
	require.Contains(t, read, `"samples":[10,14]`)
	require.Contains(t, read, `"spans":[{"start":0,"end":1},{"start":3,"end":4}]`)
}
