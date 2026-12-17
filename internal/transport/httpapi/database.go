package httpapi

import (
	"net/http"
	"strings"

	"github.com/EEG-DB/eeg-db/internal/application"
	"github.com/EEG-DB/eeg-db/internal/platform"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	"github.com/EEG-DB/eeg-db/pkg/requestctx"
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
		if err := scope.setPlatformKey(requestctx.DatabaseID(r.Context())); err != nil {
			writeError(w, http.StatusInternalServerError, "cannot identify database instance")
			return
		}
		handler(scope, w, r)
	})
}

func (s *databaseScope) setPlatformKey(database string) error {
	s.platformKey = database
	if runtime, ok := s.services.RuntimeService.(interface{ DataDir() string }); ok {
		key, err := platform.DatabaseKey(database, runtime.DataDir())
		if err != nil {
			return err
		}
		s.platformKey = key
	}
	return nil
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
