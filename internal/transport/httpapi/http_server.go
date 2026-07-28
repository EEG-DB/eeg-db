package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/internal/bootstrap"
	"github.com/eegdb/eegdb/pkg/ipallow"
	"github.com/eegdb/eegdb/pkg/logging"
	"github.com/eegdb/eegdb/pkg/server"
)

// HTTPServerConfig configures the HTTP API server.
type HTTPServerConfig struct {
	Port                  int
	ReadTimeout           time.Duration
	WriteTimeout          time.Duration
	AllowedIPs            ipallow.List
	MaxQuerySamples       int
	MaxQueryConcurrent    int
	QueryTimeout          time.Duration
	AccessLogEnabled      bool
	AccessLogIncludeQuery bool
	MetricsDisabled       bool
	PprofEnabled          bool
}

// HTTPServer is the HTTP API server for EEGDB.
type HTTPServer struct {
	databaseServer  *server.Server
	services        application.HTTPServices
	logger          *slog.Logger
	accessLogger    *slog.Logger
	httpServer      *http.Server
	maxQuerySamples int
	querySem        chan struct{}
	adminJobs       *application.AdminJobService
	databaseJobs    *databaseJobRegistry
	observability   observabilityConfig
	httpMetrics     httpMetrics
}

type databaseJobRegistry struct {
	mu   sync.RWMutex
	jobs map[string]*application.AdminJobService
}

// NewHTTPServer creates a new HTTP API server.
func NewHTTPServer(databaseServer *server.Server, cfg HTTPServerConfig, accessLogger *slog.Logger) *HTTPServer {
	logger := logging.L("api")
	if accessLogger == nil {
		accessLogger = logging.L("http.access")
	}

	readTO := cfg.ReadTimeout
	if readTO <= 0 {
		readTO = 30 * time.Second
	}
	writeTO := cfg.WriteTimeout
	if writeTO <= 0 {
		writeTO = 30 * time.Second
	}

	s := &HTTPServer{
		databaseServer:  databaseServer,
		services:        bootstrap.HTTPServices(databaseServer.Database()),
		logger:          logger,
		accessLogger:    accessLogger,
		maxQuerySamples: cfg.MaxQuerySamples,
		databaseJobs: &databaseJobRegistry{
			jobs: make(map[string]*application.AdminJobService),
		},
		observability: observabilityConfig{
			accessLogEnabled:      cfg.AccessLogEnabled,
			accessLogIncludeQuery: cfg.AccessLogIncludeQuery,
		},
	}
	if cfg.MaxQueryConcurrent > 0 {
		s.querySem = make(chan struct{}, cfg.MaxQueryConcurrent)
	}

	mux := http.NewServeMux()
	s.registerRoutes(mux, cfg)

	handler := http.Handler(mux)
	handler = ipAllowMiddleware(cfg.AllowedIPs, handler)
	handler = s.loggingMiddleware(handler)
	handler = requestIDMiddleware(handler)
	if cfg.QueryTimeout > 0 {
		handler = http.TimeoutHandler(handler, cfg.QueryTimeout, `{"error":"request timeout"}`)
	}

	s.httpServer = &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.Port),
		Handler:      handler,
		ReadTimeout:  readTO,
		WriteTimeout: writeTO,
	}

	return s
}

// Start starts the HTTP server (blocking).
func (s *HTTPServer) Start() error {
	s.logger.Info("API server starting", "addr", s.httpServer.Addr)
	return s.httpServer.ListenAndServe()
}

// Handler exposes the configured HTTP stack for black-box tests and embedding.
func (s *HTTPServer) Handler() http.Handler {
	return s.httpServer.Handler
}

// Stop gracefully shuts down the HTTP server.
func (s *HTTPServer) Stop() error {
	s.logger.Info("API server shutting down")
	s.databaseJobs.mu.Lock()
	for _, jobs := range s.databaseJobs.jobs {
		jobs.Close()
	}
	s.databaseJobs.jobs = make(map[string]*application.AdminJobService)
	s.databaseJobs.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.httpServer.Shutdown(ctx)
}

func (s *HTTPServer) adminJobsForDatabase(databaseID string) (*application.AdminJobService, error) {
	s.databaseJobs.mu.RLock()
	jobs := s.databaseJobs.jobs[databaseID]
	s.databaseJobs.mu.RUnlock()
	if jobs != nil {
		return jobs, nil
	}
	services, err := s.servicesForDatabase(databaseID)
	if err != nil {
		return nil, err
	}
	jobs = application.NewAdminJobService(services)
	s.databaseJobs.mu.Lock()
	if existing := s.databaseJobs.jobs[databaseID]; existing != nil {
		s.databaseJobs.mu.Unlock()
		jobs.Close()
		return existing, nil
	}
	s.databaseJobs.jobs[databaseID] = jobs
	s.databaseJobs.mu.Unlock()
	return jobs, nil
}
