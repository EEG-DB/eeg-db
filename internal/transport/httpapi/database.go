package httpapi

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/internal/bootstrap"
	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/requestctx"
)

type databaseHandlerFunc func(*HTTPServer, http.ResponseWriter, *http.Request)

func (s *HTTPServer) databaseHandler(handler databaseHandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		databaseID := strings.TrimSpace(r.PathValue("databaseID"))
		services, err := s.servicesForDatabase(databaseID)
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		jobs, err := s.adminJobsForDatabase(databaseID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}

		scoped := *s
		scoped.services = services
		scoped.adminJobs = jobs
		ctx := requestctx.WithDatabaseID(r.Context(), databaseID)
		r = r.WithContext(ctx)

		if strings.HasSuffix(r.URL.Path, "/auth/nonce") {
			handler(&scoped, w, r)
			return
		}
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handler(&scoped, w, r)
		})
		auth.HTTPMiddleware(services.AuthService, next).ServeHTTP(w, r)
	}
}

func (s *HTTPServer) databaseForRequestID(databaseID string) (*db.Database, error) {
	if databaseID == "" {
		return nil, fmt.Errorf("database_id is required")
	}
	if s.databaseServer == nil {
		return nil, fmt.Errorf("database server is not configured")
	}
	if database := s.databaseServer.DatabaseByName(databaseID); database != nil {
		return database, nil
	}
	return s.databaseServer.OpenDatabase(databaseID)
}

func (s *HTTPServer) servicesForDatabase(databaseID string) (application.HTTPServices, error) {
	database, err := s.databaseForRequestID(databaseID)
	if err != nil {
		return application.HTTPServices{}, err
	}
	return bootstrap.HTTPServices(database), nil
}
