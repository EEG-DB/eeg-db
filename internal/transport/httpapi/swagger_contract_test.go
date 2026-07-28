package httpapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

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
	assert.Len(t, documented, 42)
}
