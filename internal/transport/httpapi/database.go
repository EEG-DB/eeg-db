package httpapi

import (
	"net/http"
	"strings"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/internal/platform"
	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/requestctx"
)

// databaseScope contains the per-database dependencies selected for one
// request. It embeds only a pointer to the process-wide HTTP server so request
// routing never copies mutexes or atomic counters.
type databaseScope struct {
	*HTTPServer
	platformKey string
	services    application.HTTPServices
	adminJobs   application.AdminJobController
}

type databaseHandlerFunc func(*databaseScope, http.ResponseWriter, *http.Request)

// A recreated database must never inherit the previous owner's platform data.
func (s *HTTPServer) platformHandler(permission auth.Permission, handler databaseHandlerFunc) http.HandlerFunc {
	return s.databaseHandler(permission, func(scope *databaseScope, w http.ResponseWriter, r *http.Request) {
		if s.platformDB == nil {
			writeError(w, http.StatusServiceUnavailable, "platform metadata unavailable")
			return
		}
		scope.platformKey = requestctx.DatabaseID(r.Context())
		if runtime, ok := scope.services.RuntimeService.(interface{ DataDir() string }); ok {
			key, err := platform.DatabaseKey(scope.platformKey, runtime.DataDir())
			if err != nil {
				writeError(w, http.StatusInternalServerError, "cannot identify database instance")
				return
			}
			scope.platformKey = key
		}
		handler(scope, w, r)
	})
}

func (s *HTTPServer) databaseHandler(permission auth.Permission, handler databaseHandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		databaseID := strings.TrimSpace(r.PathValue("databaseID"))
		if databaseID == "" {
			writeError(w, http.StatusBadRequest, "database_id is required")
			return
		}
		authService, err := s.serviceResolver.DatabaseAuth(databaseID)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		ctx := requestctx.WithDatabaseID(r.Context(), databaseID)
		r = r.WithContext(ctx)
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			lease, err := s.serviceResolver.AcquireHTTP(databaseID)
			if err != nil {
				writeError(w, http.StatusNotFound, err.Error())
				return
			}
			defer lease.Release()
			scoped := &databaseScope{HTTPServer: s, services: lease.Services, adminJobs: lease.AdminJobs}
			handler(scoped, w, r)
		})
		if permission == 0 {
			next.ServeHTTP(w, r)
			return
		}
		auth.HTTPMiddlewareForPermission(authService, permission, next).ServeHTTP(w, r)
	}
}
