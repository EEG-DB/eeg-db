package httpapi

import (
	"context"

	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/EEG-DB/eeg-db/internal/application"

	"github.com/EEG-DB/eeg-db/pkg/audit"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/stretchr/testify/require"
)

type annotationResolver struct {
	alt application.ResearchService
	application.DatabaseServiceResolver
	application.StudyService
	application.ResearchService
	application.RuntimeService
}

func (a annotationResolver) Enabled() bool { return true }
func (a annotationResolver) DatabaseAuth(string) (application.AccessTokenValidator, error) {
	return a, nil
}
func (a annotationResolver) ValidateAccessToken(_ context.Context, token string) (auth.UserRecord, error) {
	role := auth.RoleWrite
	if token == "reader" {
		role = auth.RoleRead
	}
	return auth.UserRecord{Username: token, Role: role}, nil
}
func (a annotationResolver) GetStudyMetadata(_ context.Context, id string) (*domain.StudyMetadata, error) {
	if id == "missing" {
		return nil, domain.NotFound("study", id)
	}
	return &domain.StudyMetadata{StudyID: id, Channels: []domain.ChannelDef{{ChannelID: 0}}}, nil
}
func (a annotationResolver) Audit(audit.Event) {}
func (a annotationResolver) AcquireHTTP(name string) (application.HTTPServiceLease, error) {
	if name == "alt" {
		a.ResearchService = a.alt
	}
	return application.HTTPServiceLease{Services: application.HTTPServices{StudyService: a, ResearchService: a.ResearchService, RuntimeService: a}, Release: func() {}}, nil
}

const studyRouteForLabels = "/api/v1/databases/lab/studies/s/"

func annotationRequests(t *testing.T) func(string, string, string, string, int) string {
	t.Helper()
	store, err := domain.Open(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	require.NoError(t, store.CreateStudy(t.Context(), &domain.Study{StudyID: "s", Channels: []domain.ChannelDef{{ChannelID: 0, Label: "C3", SampleRate: 256, DataType: 1}}}))
	alt, err := domain.Open(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, alt.Close()) })
	require.NoError(t, alt.CreateStudy(t.Context(), &domain.Study{StudyID: "s"}))
	server := &HTTPServer{serviceResolver: annotationResolver{ResearchService: store, alt: alt}}
	mux := http.NewServeMux()
	server.registerAnnotationRoutes(mux)
	return func(actor, method, path, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if actor != "" {
			req.Header.Set("Authorization", "Bearer "+actor)
		}
		req.Header.Set("X-EEGDB-Operator", "spoofed")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
}

func TestAnnotationEndpoints(t *testing.T) {
	req := annotationRequests(t)
	const sets = studyRouteForLabels + "annotation-sets"
	const label = `{"label":"blink","channel_id":0,"start_us":0,"end_us":1000}`
	const body = `{"name":"a","labels":[` + label + `]}`
	req("", "POST", sets, body, 401)
	req("reader", "POST", sets, body, 403)
	req("a", "POST", strings.Replace(sets, "/s/", "/missing/", 1), body, 404)
	for _, bad := range []string{
		body + `{}`, `{"name":"x","labels":null}`,
		strings.Replace(body, `"channel_id":0`, `"channel_id":1`, 1),
		strings.Replace(body, `"start_us":0,`, "", 1),
		strings.Replace(body, `"start_us":0`, `"start_us":9000`, 1),
		strings.Replace(body, `"start_us":0`, `"confidence":2,"start_us":0`, 1),
		`{"name":"x","labels":[{"label_id":"1","label":"a","start_us":0,"end_us":0},{"label_id":"1","label":"b","start_us":0,"end_us":0}]}`,
	} {
		req("a", "POST", sets, bad, 400)
	}
	var v domain.AnnotationVersion
	require.NoError(t, json.Unmarshal([]byte(req("a", "POST", sets, body, 201)), &v))
	require.Equal(t, "a", v.Owner)
	path := sets + "/" + v.SetID
	req("b", "GET", path, "", 404)
	req("a", "GET", path+"?revision=0", "", 400)
	req("a", "POST", path+"/revisions", `{"base_revision":1,"labels":[]}`, 201)
	req("a", "POST", path+"/revisions", `{"base_revision":1,"labels":[]}`, 409)
	req("b", "POST", path+"/publish", `{"revision":2}`, 404)
	req("a", "POST", path+"/publish", `{"revision":2}`, 200)
	req("reader", "GET", path+"?revision=2", "", 200)
	req("reader", "GET", path+"?revision=1", "", 404)
	req("a", "GET", strings.Replace(path, "/lab/", "/alt/", 1), "", 404)
	req("a", "GET", strings.Replace(path, "/s/", "/alt/", 1), "", 404)
	require.NotContains(t, req("reader", "GET", sets, "", 200), `"labels"`)
}
