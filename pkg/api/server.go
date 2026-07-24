package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/ipallow"

	httpSwagger "github.com/swaggo/http-swagger"
)

// HTTPServerConfig configures the HTTP API server.
type HTTPServerConfig struct {
	Port               int
	ReadTimeout        time.Duration
	WriteTimeout       time.Duration
	AllowedIPs         ipallow.List
	MaxQuerySamples    int
	MaxQueryConcurrent int
	QueryTimeout       time.Duration
}

// Server is the HTTP API server for EEGDB
type Server struct {
	database        *db.DB
	logger          *slog.Logger
	http            *http.Server
	maxQuerySamples int
	querySem        chan struct{}
	adminJobs       *adminJobStore
}

// NewServer creates a new API server.
func NewServer(database *db.DB, cfg HTTPServerConfig) *Server {
	logger := common.L("api")

	readTO := cfg.ReadTimeout
	if readTO <= 0 {
		readTO = 30 * time.Second
	}
	writeTO := cfg.WriteTimeout
	if writeTO <= 0 {
		writeTO = 30 * time.Second
	}

	s := &Server{
		database:        database,
		logger:          logger,
		maxQuerySamples: cfg.MaxQuerySamples,
		adminJobs:       newAdminJobStore(),
	}
	if cfg.MaxQueryConcurrent > 0 {
		s.querySem = make(chan struct{}, cfg.MaxQueryConcurrent)
	}

	mux := http.NewServeMux()
	s.registerRoutes(mux)

	handler := auth.HTTPMiddleware(database.Auth(), mux)
	handler = loggingMiddleware(s.logger, handler)
	handler = ipAllowMiddleware(cfg.AllowedIPs, handler)
	if cfg.QueryTimeout > 0 {
		handler = http.TimeoutHandler(handler, cfg.QueryTimeout, `{"error":"request timeout"}`)
	}

	s.http = &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.Port),
		Handler:      handler,
		ReadTimeout:  readTO,
		WriteTimeout: writeTO,
	}

	return s
}

// registerRoutes sets up the small set of top-level HTTP prefixes.
//
// Most study-specific APIs share /api/v1/studies/{id}/... and are dispatched
// by handleStudyDetail. That keeps the new API surface visible in one place:
// events, trials, epochs, ERP, PSD, and quality all hang off the study resource.
func (s *Server) registerRoutes(mux *http.ServeMux) {
	// Swagger UI
	mux.HandleFunc("/swagger/", httpSwagger.WrapHandler)

	// EDF import — register before /studies/ prefix routes
	mux.HandleFunc("/api/v1/import/edf", s.handleImportEDF)

	// Studies - specific paths first
	mux.HandleFunc("/api/v1/studies/search", s.handleSearchStudies)
	mux.HandleFunc("/api/v1/studies/", s.handleStudyDetail)
	mux.HandleFunc("/api/v1/studies", s.handleStudies)

	// Stats
	mux.HandleFunc("/api/v1/stats", s.handleStats)
	mux.HandleFunc("/metrics", s.handleMetrics)

	// Runtime logging (debug / perf)
	mux.HandleFunc("/api/v1/admin/logging", s.handleAdminLogging)
	mux.HandleFunc("/api/v1/admin/check", s.handleAdminCheck)
	mux.HandleFunc("/api/v1/admin/check/jobs/", s.handleAdminCheckJob)
	mux.HandleFunc("/api/v1/admin/jobs/", s.handleAdminJob)
	mux.HandleFunc("/api/v1/admin/jobs", s.handleAdminJobs)
	mux.HandleFunc("/api/v1/admin/compact", s.handleAdminCompact)
	mux.HandleFunc("/api/v1/admin/tokens", s.handleAdminTokens)
	mux.HandleFunc("/api/v1/admin/tokens/", s.handleAdminTokenRevoke)

	// Auth nonce (public when auth enabled)
	mux.HandleFunc("/api/v1/auth/nonce", s.handleAuthNonce)

	// Health check
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
}

// handleStudies routes /api/v1/studies (POST=create, GET=list)
func (s *Server) handleStudies(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		s.handleCreateStudy(w, r)
	case http.MethodGet:
		s.handleListStudies(w, r)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleStudyDetail routes /api/v1/studies/{id}/... subpaths.
//
// This is the main HTTP call-chain switch:
// - metadata and raw data handlers stay in handlers.go / handlers_phase3.go
// - semantic event/trial/epoch/ERP/PSD handlers live in focused files
// - quality handlers manage annotation CRUD, scans, and scores
//
// New APIs should prefer study-level subresources such as /psd?channels=0,1
// instead of adding older channel-shaped one-off endpoints.
func (s *Server) handleStudyDetail(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path

	// Determine sub-resource from path
	// /api/v1/studies/{id}
	// /api/v1/studies/{id}/export
	// /api/v1/studies/{id}/flush
	// /api/v1/studies/{id}/channels/{ch}/data

	rest := path[len("/api/v1/studies/"):]

	if rest == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}

	// Check for sub-routes
	if idx := findSubRoute(rest); idx > 0 {
		subPath := rest[idx:]
		switch {
		case subPath == "/export":
			s.handleExportEDF(w, r)
			return
		case subPath == "/flush":
			s.handleFlushMemTable(w, r)
			return
		case subPath == "/events":
			s.handleQueryEvents(w, r)
			return
		case subPath == "/trials":
			s.handleQueryTrials(w, r)
			return
		case subPath == "/epochs":
			s.handleQueryEpochs(w, r)
			return
		case subPath == "/erp":
			s.handleQueryERP(w, r)
			return
		case subPath == "/psd":
			s.handleQueryMultiPSD(w, r)
			return
		case subPath == "/quality/scores":
			s.handleQualityScores(w, r)
			return
		case subPath == "/quality/score":
			s.handleQualityScore(w, r)
			return
		case subPath == "/quality":
			s.handleQuality(w, r)
			return
		case subPath == "/quality/scan":
			s.handleQualityScan(w, r)
			return
		case len(subPath) >= 10 && strings.HasPrefix(subPath, "/channels/"):
			parts := subPath[1:]
			segments := splitPath(parts)
			if len(segments) == 2 && segments[0] == "channels" && segments[1] == "data" {
				if r.Method == http.MethodGet && r.URL.Query().Get("ids") != "" {
					s.handleQueryMultiChannel(w, r)
				} else {
					writeError(w, http.StatusBadRequest, "use ?ids=0,1,2 for multi-channel query")
				}
				return
			}
			// /channels/{ch}/data
			if len(segments) >= 3 && segments[0] == "channels" && segments[2] == "data" {
				if r.Method == http.MethodGet {
					s.handleQueryChannel(w, r)
				} else if r.Method == http.MethodPost {
					s.handleWriteSample(w, r)
				} else {
					writeError(w, http.StatusMethodNotAllowed, "method not allowed")
				}
				return
			}
			if len(segments) >= 3 && segments[0] == "channels" && segments[2] == "arrow" {
				s.handleExportChannelArrow(w, r)
				return
			}
		case subPath == "/batch":
			if r.Method == http.MethodPost {
				s.handleWriteBatch(w, r)
			} else {
				writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			}
			return
		}
	}

	// Direct study operations
	switch r.Method {
	case http.MethodGet:
		s.handleGetStudy(w, r)
	case http.MethodPut:
		s.handleUpdateStudy(w, r)
	case http.MethodDelete:
		s.handleDeleteStudy(w, r)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// findSubRoute finds the position of the first "/" after the study ID
func findSubRoute(rest string) int {
	for i, c := range rest {
		if c == '/' {
			return i
		}
	}
	return -1
}

func splitPath(path string) []string {
	var parts []string
	for _, p := range splitString(path, "/") {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return parts
}

func splitString(s, sep string) []string {
	var result []string
	start := 0
	for i := 0; i+len(sep) <= len(s); i++ {
		if s[i:i+len(sep)] == sep {
			result = append(result, s[start:i])
			start = i + len(sep)
		}
	}
	result = append(result, s[start:])
	return result
}

// Start starts the HTTP server (blocking)
func (s *Server) Start() error {
	s.logger.Info("API server starting", "addr", s.http.Addr)
	return s.http.ListenAndServe()
}

// Stop gracefully shuts down the server
func (s *Server) Stop() error {
	s.logger.Info("API server shutting down")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.http.Shutdown(ctx)
}

// osMkdirAll and osCreate wrappers for file operations in handlers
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
