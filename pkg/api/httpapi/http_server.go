package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/auth"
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
	services        application.HTTPServices
	logger          *slog.Logger
	accessLogger    *slog.Logger
	httpServer      *http.Server
	maxQuerySamples int
	querySem        chan struct{}
	adminJobs       *application.AdminJobService
	observability   observabilityConfig
	httpMetrics     httpMetrics
}

// NewHTTPServer creates a new HTTP API server.
func NewHTTPServer(services application.HTTPServices, cfg HTTPServerConfig, accessLogger *slog.Logger) *HTTPServer {
	return NewHTTPServerWithService(services, cfg, accessLogger)
}

// NewHTTPServerWithService creates an HTTP API server from the application
// service boundary. It is useful for embedding and focused transport tests.
func NewHTTPServerWithService(services application.HTTPServices, cfg HTTPServerConfig, accessLogger *slog.Logger) *HTTPServer {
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
		services:        services,
		logger:          logger,
		accessLogger:    accessLogger,
		maxQuerySamples: cfg.MaxQuerySamples,
		adminJobs:       application.NewAdminJobService(services),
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

	handler := auth.HTTPMiddleware(services.AuthService, mux)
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
	s.adminJobs.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.httpServer.Shutdown(ctx)
}

// osMkdirAll and osCreate wrappers for file operations in handlers.
func init() {
	osMkdirAll = func(path string, perm uint32) error {
		return os.MkdirAll(path, os.FileMode(perm))
	}
	osCreate = func(name string) (*os.File, error) {
		return os.Create(name)
	}
}

var osMkdirAll func(string, uint32) error
var osCreate func(string) (*os.File, error)
