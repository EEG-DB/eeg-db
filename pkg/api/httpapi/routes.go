package httpapi

import (
	"net/http"
	"net/http/pprof"

	httpSwagger "github.com/swaggo/http-swagger"
)

// registerRoutes registers infrastructure endpoints and the current API version.
func (s *HTTPServer) registerRoutes(mux *http.ServeMux, cfg HTTPServerConfig) {
	mux.HandleFunc("GET /swagger/", httpSwagger.WrapHandler)
	mux.HandleFunc("GET /health", handleHealth)
	if !cfg.MetricsDisabled {
		mux.HandleFunc("GET /metrics", s.handleMetrics)
	}
	if cfg.PprofEnabled {
		s.registerPprofRoutes(mux)
	}

	s.registerV1Routes(mux)
}

// registerV1Routes keeps all v1 endpoints together so a future v2 can coexist
// without method or path checks inside handlers.
func (s *HTTPServer) registerV1Routes(mux *http.ServeMux) {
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
}

// handleHealth godoc
// @Summary      Health check
// @Description  Report whether the HTTP process is running
// @Tags         system
// @Produce      json
// @Success      200  {object}  map[string]string
// @Router       /health [get]
func handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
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
