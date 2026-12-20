package httpapi

import (
	"context"
	"crypto/tls"
	"database/sql"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/EEG-DB/eeg-db/internal/application"
	"github.com/EEG-DB/eeg-db/internal/platform"
	"github.com/EEG-DB/eeg-db/pkg/ipallow"
	"github.com/EEG-DB/eeg-db/pkg/logging"
)

// HTTPServerConfig configures the HTTP API server.
type HTTPServerConfig struct {
	Archive               *platform.Archive
	PlatformDB            *sql.DB
	Port                  int
	ReadTimeout           time.Duration
	WriteTimeout          time.Duration
	AllowedIPs            ipallow.List
	BindAddress           string
	TrustedProxies        ipallow.List
	MaxQuerySamples       int
	MaxReadSamples        int
	MaxQueryConcurrent    int
	QueryTimeout          time.Duration
	AccessLogEnabled      bool
	AccessLogIncludeQuery bool
	MetricsDisabled       bool
	PprofEnabled          bool
	TLSCertFile           string
	TLSKeyFile            string
}

// HTTPServer is the HTTP API server for EEGDB.
type HTTPServer struct {
	archive         *platform.Archive
	platformDB      *sql.DB
	serviceResolver application.DatabaseServiceResolver
	logger          *slog.Logger
	accessLogger    *slog.Logger
	httpServer      *http.Server
	maxQuerySamples int
	maxReadSamples  int
	querySem        chan struct{}
	observability   observabilityConfig
	httpMetrics     httpMetrics
	loginSem        chan struct{}
	loginLimiter    *loginAttemptLimiter
	tlsCertFile     string
	tlsKeyFile      string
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
		archive:         cfg.Archive,
		platformDB:      cfg.PlatformDB,
		serviceResolver: serviceResolver,
		logger:          logger,
		accessLogger:    accessLogger,
		maxQuerySamples: cfg.MaxQuerySamples,
		maxReadSamples:  cfg.MaxReadSamples,
		observability: observabilityConfig{
			accessLogEnabled:      cfg.AccessLogEnabled,
			accessLogIncludeQuery: cfg.AccessLogIncludeQuery,
		},
		tlsCertFile:  cfg.TLSCertFile,
		tlsKeyFile:   cfg.TLSKeyFile,
		loginSem:     make(chan struct{}, maxConcurrentLogins),
		loginLimiter: newLoginAttemptLimiter(),
	}
	if cfg.MaxQueryConcurrent > 0 {
		s.querySem = make(chan struct{}, cfg.MaxQueryConcurrent)
	}
	mux := http.NewServeMux()
	s.registerRoutes(mux, cfg)

	handler := http.Handler(mux)
	if cfg.TrustedProxies.Enabled() {
		handler = proxyTLSMiddleware(cfg.TrustedProxies, handler)
	}
	handler = ipAllowMiddleware(cfg.AllowedIPs, handler)
	handler = s.loggingMiddleware(handler)
	handler = requestIDMiddleware(handler)
	if cfg.QueryTimeout > 0 {
		handler = http.TimeoutHandler(handler, cfg.QueryTimeout, `{"error":"request timeout"}`)
	}

	s.httpServer = &http.Server{
		Addr:         net.JoinHostPort(cfg.BindAddress, fmt.Sprint(cfg.Port)),
		Handler:      handler,
		ReadTimeout:  readTO,
		WriteTimeout: writeTO,
		TLSConfig:    &tls.Config{MinVersion: tls.VersionTLS12},
	}

	return s
}

// Start starts the HTTP server (blocking).
func (s *HTTPServer) Start() error {
	s.logger.Info("API server starting", "addr", s.httpServer.Addr)
	if s.tlsCertFile != "" {
		return s.httpServer.ListenAndServeTLS(s.tlsCertFile, s.tlsKeyFile)
	}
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
	return s.httpServer.Shutdown(ctx)
}
