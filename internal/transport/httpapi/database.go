package httpapi

import (
	"net/http"
	"strings"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/internal/bootstrap"
	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/requestctx"
)

// databaseScope contains the per-database dependencies selected for one
// request. It embeds only a pointer to the process-wide HTTP server so request
// routing never copies mutexes or atomic counters.
type databaseScope struct {
	*HTTPServer
	services  application.HTTPServices
	adminJobs *application.AdminJobService
}

type databaseHandlerFunc func(*databaseScope, http.ResponseWriter, *http.Request)

func (s *HTTPServer) databaseHandler(handler databaseHandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		databaseID := strings.TrimSpace(r.PathValue("databaseID"))
		if databaseID == "" {
			writeError(w, http.StatusBadRequest, "database_id is required")
			return
		}
		lease, err := s.databaseServer.AcquireDatabase(databaseID)
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		defer lease.Release()
		services := bootstrap.HTTPServices(lease.Database)
		jobs, err := s.adminJobsForDatabase(databaseID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}

		scoped := &databaseScope{
			HTTPServer: s,
			services:   services,
			adminJobs:  jobs,
		}
		ctx := requestctx.WithDatabaseID(r.Context(), databaseID)
		r = r.WithContext(ctx)

		if strings.HasSuffix(r.URL.Path, "/auth/nonce") {
			handler(scoped, w, r)
			return
		}
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handler(scoped, w, r)
		})
		auth.HTTPMiddleware(services.AuthService, next).ServeHTTP(w, r)
	}
}
