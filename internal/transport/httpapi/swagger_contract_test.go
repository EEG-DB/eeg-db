package httpapi

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/EEG-DB/eeg-db/internal/platform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	staticRoutePattern   = regexp.MustCompile(`mux\.HandleFunc\("([A-Z]+) ([^"]+)"`)
	databaseRoutePattern = regexp.MustCompile(`handle\("([A-Z]+) "\+prefix\+"([^"]+)"`)
)

func TestSwaggerDocumentsEveryStaticHTTPRoute(t *testing.T) {
	_, filename, _, ok := runtime.Caller(0)
	require.True(t, ok)
	packageDir := filepath.Dir(filename)

	routesSource, err := os.ReadFile(filepath.Join(packageDir, "routes.go"))
	require.NoError(t, err)
	expected := make(map[string]struct{})
	for _, match := range staticRoutePattern.FindAllStringSubmatch(string(routesSource), -1) {
		key := match[1] + " " + match[2]
		if key == "GET /swagger/" {
			continue
		}
		expected[key] = struct{}{}
	}
	for _, match := range databaseRoutePattern.FindAllStringSubmatch(string(routesSource), -1) {
		key := match[1] + " /api/v1/databases/{databaseID}" + match[2]
		expected[key] = struct{}{}
	}

	// The remaining routes are registered by feature-specific helpers, outside
	// routes.go. Keep their public contract independent of the generated spec.
	for _, route := range []string{
		"GET /studies/{studyID}/person",
		"POST /studies/{studyID}/person",
		"POST /studies/{studyID}/person/unlink",
		"POST /persons/merge",
		"POST /persons/distinct",
		"POST /persons/merges/{mergeID}/undo",
		"GET /persons/{personID}/history",
		"GET /persons/{personID}/studies",
		"POST /duplicates/check",
		"POST /studies/{studyID}/annotation-sets",
		"GET /studies/{studyID}/annotation-sets",
		"GET /studies/{studyID}/annotation-sets/{setID}",
		"POST /studies/{studyID}/annotation-sets/{setID}/revisions",
		"POST /studies/{studyID}/annotation-sets/{setID}/publish",
		"POST /studies/{studyID}/annotation-tasks",
		"GET /studies/{studyID}/annotation-tasks",
		"GET /studies/{studyID}/annotation-tasks/{taskID}",
		"POST /studies/{studyID}/annotation-tasks/{taskID}/submit",
		"POST /studies/{studyID}/annotation-tasks/{taskID}/review",
		"POST /studies/{studyID}/annotation-tasks/{taskID}/publish",
		"POST /datasets",
		"GET /datasets",
		"GET /datasets/{snapshotID}",
		"GET /datasets/{snapshotID}/check",
		"POST /windows",
	} {
		method, suffix, _ := strings.Cut(route, " ")
		expected[method+" /api/v1/databases/{databaseID}"+suffix] = struct{}{}
	}

	// Enable optional route groups. Handler only matches a pattern and never
	// invokes a handler, so the registry and archive need no backing database.
	server := &HTTPServer{platformDB: new(sql.DB), archive: new(platform.Archive)}
	mux := http.NewServeMux()
	server.registerRoutes(mux, HTTPServerConfig{})
	pathParam := regexp.MustCompile(`\{[^}]+\}`)
	for key := range expected {
		method, template, _ := strings.Cut(key, " ")
		path := pathParam.ReplaceAllString(template, "example")
		_, pattern := mux.Handler(httptest.NewRequest(method, path, nil))
		assert.Equal(t, key, pattern, "route does not match the production mux")
	}

	swaggerData, err := os.ReadFile(filepath.Join(packageDir, "..", "..", "..", "docs", "swagger.json"))
	require.NoError(t, err)
	var document struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	require.NoError(t, json.Unmarshal(swaggerData, &document))

	documented := make(map[string]struct{})
	for path, operations := range document.Paths {
		for method := range operations {
			documented[strings.ToUpper(method)+" "+path] = struct{}{}
		}
	}

	assert.Equal(t, expected, documented)
}
