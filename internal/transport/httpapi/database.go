package httpapi

import (
	"net/http"
	"strings"

	"github.com/EEG-DB/eeg-db/internal/application"

	"github.com/EEG-DB/eeg-db/pkg/auth"
	"github.com/EEG-DB/eeg-db/pkg/requestctx"
)

// databaseScope contains the per-database dependencies selected for one
// request. It embeds only a pointer to the process-wide HTTP server so request
// routing never copies mutexes or atomic counters.
type databaseScope struct {
	*HTTPServer

	services  application.HTTPServices
	adminJobs application.AdminJobController
}

type databaseHandlerFunc func(*databaseScope, http.ResponseWriter, *http.Request)

func (s *HTTPServer) platformHandler(permission auth.Permission, handler databaseHandlerFunc) http.HandlerFunc {
	return s.databaseHandler(permission, func(scope *databaseScope, w http.ResponseWriter, r *http.Request) {
		if scope.services.ResearchService == nil {
			writeError(w, http.StatusServiceUnavailable, "research unavailable")
			return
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
