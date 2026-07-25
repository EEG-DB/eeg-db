package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/pprof"
	"os"
	"time"

	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/ipallow"

	httpSwagger "github.com/swaggo/http-swagger"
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
	database        *db.DB
	logger          *slog.Logger
	accessLogger    *slog.Logger
	httpServer      *http.Server
	maxQuerySamples int
	querySem        chan struct{}
	adminJobs       *adminJobStore
	observability   observabilityConfig
	httpMetrics     httpMetrics
}

// NewHTTPServer creates a new HTTP API server.
func NewHTTPServer(database *db.DB, cfg HTTPServerConfig, accessLogger *slog.Logger) *HTTPServer {
	logger := common.L("api")
	if accessLogger == nil {
		accessLogger = common.L("http.access")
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
		database:        database,
		logger:          logger,
		accessLogger:    accessLogger,
		maxQuerySamples: cfg.MaxQuerySamples,
		adminJobs:       newAdminJobStore(),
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

	handler := auth.HTTPMiddleware(database.Auth(), mux)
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

// registerRoutes declares every endpoint with its HTTP method and path parameters.
func (s *HTTPServer) registerRoutes(mux *http.ServeMux, cfg HTTPServerConfig) {
	mux.HandleFunc("GET /swagger/", httpSwagger.WrapHandler)

	mux.HandleFunc("POST /api/v1/import/edf", s.handleImportEDF)

	mux.HandleFunc("GET /api/v1/studies/search", s.handleSearchStudies)
	mux.HandleFunc("GET /api/v1/studies", s.handleListStudies)
	mux.HandleFunc("POST /api/v1/studies", s.handleCreateStudy)
	mux.HandleFunc("GET /api/v1/studies/{studyID}", s.handleGetStudy)
	mux.HandleFunc("PUT /api/v1/studies/{studyID}", s.handleUpdateStudy)
	mux.HandleFunc("DELETE /api/v1/studies/{studyID}", s.handleDeleteStudy)

	mux.HandleFunc("POST /api/v1/studies/{studyID}/export", s.handleExportEDF)
	mux.HandleFunc("POST /api/v1/studies/{studyID}/flush", s.handleFlushMemTable)
	mux.HandleFunc("GET /api/v1/studies/{studyID}/events", s.handleReadEventsHTTP)
	mux.HandleFunc("POST /api/v1/studies/{studyID}/events", s.handleWriteEventsHTTP)
	mux.HandleFunc("GET /api/v1/studies/{studyID}/trials", s.handleQueryTrials)
	mux.HandleFunc("GET /api/v1/studies/{studyID}/epochs", s.handleQueryEpochs)
	mux.HandleFunc("GET /api/v1/studies/{studyID}/erp", s.handleQueryERP)
	mux.HandleFunc("GET /api/v1/studies/{studyID}/psd", s.handleQueryMultiPSD)
	mux.HandleFunc("GET /api/v1/studies/{studyID}/quality", s.handleQueryQuality)
	mux.HandleFunc("POST /api/v1/studies/{studyID}/quality", s.handleAddQualityAnnotation)
	mux.HandleFunc("POST /api/v1/studies/{studyID}/quality/scan", s.handleQualityScan)
	mux.HandleFunc("GET /api/v1/studies/{studyID}/quality/score", s.handleQualityScore)
	mux.HandleFunc("GET /api/v1/studies/{studyID}/quality/scores", s.handleQualityScores)
	mux.HandleFunc("GET /api/v1/studies/{studyID}/channels/data", s.handleQueryMultiChannel)
	mux.HandleFunc("GET /api/v1/studies/{studyID}/channels/{channelID}/data", s.handleQueryChannel)
	mux.HandleFunc("POST /api/v1/studies/{studyID}/channels/{channelID}/data", s.handleWriteSample)
	mux.HandleFunc("GET /api/v1/studies/{studyID}/channels/{channelID}/arrow", s.handleExportChannelArrow)
	mux.HandleFunc("POST /api/v1/studies/{studyID}/batch", s.handleWriteBatch)

	mux.HandleFunc("GET /api/v1/stats", s.handleStats)
	if !cfg.MetricsDisabled {
		mux.HandleFunc("GET /metrics", s.handleMetrics)
	}
	if cfg.PprofEnabled {
		s.registerPprofRoutes(mux)
	}

	mux.HandleFunc("GET /api/v1/admin/logging", s.getAdminLogging)
	mux.HandleFunc("PUT /api/v1/admin/logging", s.updateAdminLogging)
	mux.HandleFunc("PATCH /api/v1/admin/logging", s.updateAdminLogging)
	mux.HandleFunc("GET /api/v1/admin/check", s.handleAdminCheck)
	mux.HandleFunc("GET /api/v1/admin/check/jobs/{jobID}", s.handleAdminCheckJob)
	mux.HandleFunc("GET /api/v1/admin/jobs", s.listAdminJobs)
	mux.HandleFunc("POST /api/v1/admin/jobs", s.createAdminJob)
	mux.HandleFunc("GET /api/v1/admin/jobs/{jobID}", s.getAdminJob)
	mux.HandleFunc("DELETE /api/v1/admin/jobs/{jobID}", s.cancelAdminJob)
	mux.HandleFunc("POST /api/v1/admin/compact", s.handleAdminCompact)
	mux.HandleFunc("GET /api/v1/admin/tokens", s.listAPITokens)
	mux.HandleFunc("POST /api/v1/admin/tokens", s.createAPIToken)
	mux.HandleFunc("DELETE /api/v1/admin/tokens/{tokenID}", s.handleAdminTokenRevoke)

	mux.HandleFunc("GET /api/v1/auth/nonce", s.handleAuthNonce)

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
}

func (s *HTTPServer) registerPprofRoutes(mux *http.ServeMux) {
	const prefix = "/api/v1/admin/debug/pprof"
	mux.HandleFunc("GET "+prefix+"/", pprof.Index)
	mux.HandleFunc("GET "+prefix+"/cmdline", pprof.Cmdline)
	mux.HandleFunc("GET "+prefix+"/profile", pprof.Profile)
	mux.HandleFunc("GET "+prefix+"/symbol", pprof.Symbol)
	mux.HandleFunc("POST "+prefix+"/symbol", pprof.Symbol)
	mux.HandleFunc("GET "+prefix+"/trace", pprof.Trace)
	mux.HandleFunc("GET "+prefix+"/{profile}", func(w http.ResponseWriter, r *http.Request) {
		pprof.Handler(r.PathValue("profile")).ServeHTTP(w, r)
	})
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
