package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	db "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/EEG-DB/eeg-db/internal/bootstrap"
	dbserver "github.com/EEG-DB/eeg-db/pkg/server"
	"github.com/stretchr/testify/require"
)

func TestWindowBatchHTTP(t *testing.T) {
	server, err := dbserver.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, server.Close()) })
	resolver := bootstrap.NewDatabaseServiceResolver(server)
	t.Cleanup(func() { require.NoError(t, resolver.Close()) })
	lease, err := resolver.AcquireHTTP("default")
	require.NoError(t, err)
	defer lease.Release()
	create := func(name string, rate float64) string {
		study, err := lease.Services.CreateStudyMetadata(t.Context(), &db.StudyMetadata{
			Name: name, Channels: []db.ChannelDef{
				{ChannelID: 0, Label: "F3", Unit: "uV", SampleRate: rate, DataType: db.DataTypeADC_RAW_INT16,
					DigitalMin: -2048, DigitalMax: 2047, PhysicalMin: -4096, PhysicalMax: 4094},
				{ChannelID: 1, Label: "F4", Unit: "V", SampleRate: rate, DataType: db.DataTypeFLOAT32},
			},
		})
		require.NoError(t, err)
		for _, index := range []uint64{1, 3} {
			require.NoError(t, lease.Services.WriteSample(t.Context(), study.StudyID, 0, index, int16(index)))
		}
		require.NoError(t, lease.Services.FlushMemTable(t.Context(), study.StudyID))
		return study.StudyID
	}
	a, b := create("first", 256), create("second", 1000)
	s := NewHTTPServer(resolver, HTTPServerConfig{MaxQuerySamples: 9, MaxQueryConcurrent: 1}, nil)
	mux := http.NewServeMux()
	s.registerWindowRoutes(mux)
	post := func(body string, want int) string {
		t.Helper()
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/v1/databases/default/windows", strings.NewReader(body)))
		require.Equal(t, want, rr.Code, rr.Body.String())
		return rr.Body.String()
	}
	one := fmt.Sprintf(`{"study_id":%q,"channels":[0],"start_us":1,"end_us":3001,"physical":true}`, b)
	two := fmt.Sprintf(`{"study_id":%q,"channels":[1,0],"idx_start":1,"idx_end":4}`, a)
	body := `{"windows":[` + one + "," + two + "]}"
	var response struct {
		Windows []map[string]any `json:"windows"`
	}
	require.NoError(t, json.Unmarshal([]byte(post(body, 200)), &response))
	require.Len(t, response.Windows, 2)
	first, second := response.Windows[0], response.Windows[1]
	require.Equal(t, b, first["study_id"])
	require.Equal(t, 1000.0, first["sample_rate"])
	require.Equal(t, 1.0, first["idx_start"])
	require.Equal(t, 4.0, first["idx_end"])
	ch := first["channels"].([]any)[0].(map[string]any)
	require.Equal(t, "uV", ch["unit"])
	require.Equal(t, []any{2.0, 6.0}, ch["samples"])
	require.Equal(t, []any{map[string]any{"start": 1.0, "end": 2.0}, map[string]any{"start": 3.0, "end": 4.0}}, ch["spans"])
	require.Equal(t, a, second["study_id"])
	require.Equal(t, []any{"F4", "F3"}, second["labels"])
	require.Equal(t, []any{}, second["channels"].([]any)[0].(map[string]any)["samples"])
	require.Equal(t, []any{1.0, 3.0}, second["channels"].([]any)[1].(map[string]any)["samples"])
	post(`{"windows":[`+two+","+two+"]}", 413)
	post(`{"windows":[`+one+`,{"study_id":"missing","channels":[0],"idx_start":1,"idx_end":2}]}`, 404)
	post(strings.Replace(body, `"idx_end":4`, `"idx_end":1`, 1), 400)
	post(strings.Replace(body, `"idx_end":4`, `"idx_end":4,"end_us":1`, 1), 400)
	post(strings.Replace(body, `"idx_end":4`, `"idx_end":18446744073709551615`, 1), 400)
	post(strings.Replace(body, `"idx_end":4`, `"idx_edn":4`, 1), 400)
	post(body+"{}", 400)
	post(strings.Repeat(" ", 1<<20)+body, 413)
	post(`{"windows":[]}`, 400)
	s.querySem <- struct{}{}
	post(body, 429)
}
