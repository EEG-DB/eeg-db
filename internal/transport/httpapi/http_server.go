package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/ipallow"
	"github.com/eegdb/eegdb/pkg/logging"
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
	serviceResolver application.DatabaseServiceResolver
	logger          *slog.Logger
	accessLogger    *slog.Logger
	httpServer      *http.Server
	maxQuerySamples int
	querySem        chan struct{}
	adminJobs       *application.AdminJobService
	databaseJobs    *databaseJobRegistry
	stopLifecycle   func()
	observability   observabilityConfig
	httpMetrics     httpMetrics
}

type databaseJobRegistry struct {
	mu   sync.RWMutex
	jobs map[string]*application.AdminJobService
}

// NewHTTPServer creates a new HTTP API server.
func NewHTTPServer(serviceResolver application.DatabaseServiceResolver, cfg HTTPServerConfig, accessLogger *slog.Logger) *HTTPServer {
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
		serviceResolver: serviceResolver,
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
	if lifecycle, ok := serviceResolver.(application.DatabaseLifecycleSource); ok {
		s.stopLifecycle = lifecycle.SubscribeDatabaseLifecycle(s.handleDatabaseLifecycle)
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
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if s.stopLifecycle != nil {
		s.stopLifecycle()
		s.stopLifecycle = nil
	}
	s.databaseJobs.mu.Lock()
	jobsByDatabase := s.databaseJobs.jobs
	s.databaseJobs.jobs = make(map[string]*application.AdminJobService)
	s.databaseJobs.mu.Unlock()
	var jobErr error
	for _, jobs := range jobsByDatabase {
		if err := jobs.CloseContext(ctx); err != nil {
			jobErr = errors.Join(jobErr, err)
		}
	}
	return errors.Join(jobErr, s.httpServer.Shutdown(ctx))
}

func (s *HTTPServer) handleDatabaseLifecycle(event application.DatabaseLifecycleEvent) {
	if event.Type != application.DatabaseLifecycleDeleted {
		return
	}
	s.databaseJobs.mu.Lock()
	jobs := s.databaseJobs.jobs[event.DatabaseID]
	delete(s.databaseJobs.jobs, event.DatabaseID)
	s.databaseJobs.mu.Unlock()
	if jobs != nil {
		jobs.Close()
	}
}

func (s *HTTPServer) adminJobsForDatabase(databaseID string) (*application.AdminJobService, error) {
	s.databaseJobs.mu.RLock()
	jobs := s.databaseJobs.jobs[databaseID]
	s.databaseJobs.mu.RUnlock()
	if jobs != nil {
		return jobs, nil
	}
	jobs = application.NewAdminJobService(&databaseAdminOperations{
		resolver:   s.serviceResolver,
		databaseID: databaseID,
	})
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
