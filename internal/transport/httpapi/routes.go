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
	mux.HandleFunc("GET /api/v1/process/auth/nonce", s.handleProcessAuthNonce)
	mux.HandleFunc("GET /api/v1/process/admin/logging", s.processAdminHandler(s.getAdminLogging))
	mux.HandleFunc("PUT /api/v1/process/admin/logging", s.processAdminHandler(s.updateAdminLogging))
	mux.HandleFunc("PATCH /api/v1/process/admin/logging", s.processAdminHandler(s.updateAdminLogging))
	if cfg.PprofEnabled {
		s.registerPprofRoutes(mux)
	}

	s.registerV1Routes(mux)
}

// registerV1Routes keeps all v1 endpoints together so a future v2 can coexist
// without method or path checks inside handlers.
func (s *HTTPServer) registerV1Routes(mux *http.ServeMux) {
	const prefix = "/api/v1/databases/{databaseID}"
	handle := func(pattern string, handler databaseHandlerFunc) {
		mux.HandleFunc(pattern, s.databaseHandler(handler))
	}

	handle("POST "+prefix+"/import/edf", (*databaseScope).handleImportEDF)

	handle("GET "+prefix+"/studies/search", (*databaseScope).handleSearchStudies)
	handle("GET "+prefix+"/studies", (*databaseScope).handleListStudies)
	handle("POST "+prefix+"/studies", (*databaseScope).handleCreateStudy)
	handle("GET "+prefix+"/studies/{studyID}", (*databaseScope).handleGetStudy)
	handle("PATCH "+prefix+"/studies/{studyID}", (*databaseScope).handleUpdateStudy)
	handle("DELETE "+prefix+"/studies/{studyID}", (*databaseScope).handleDeleteStudy)

	handle("POST "+prefix+"/studies/{studyID}/export", (*databaseScope).handleExportEDF)
	handle("POST "+prefix+"/studies/{studyID}/flush", (*databaseScope).handleFlushMemTable)
	handle("GET "+prefix+"/studies/{studyID}/events", (*databaseScope).handleReadEventsHTTP)
	handle("POST "+prefix+"/studies/{studyID}/events", (*databaseScope).handleWriteEventsHTTP)
	handle("GET "+prefix+"/studies/{studyID}/trials", (*databaseScope).handleQueryTrials)
	handle("GET "+prefix+"/studies/{studyID}/epochs", (*databaseScope).handleQueryEpochs)
	handle("GET "+prefix+"/studies/{studyID}/erp", (*databaseScope).handleQueryERP)
	handle("GET "+prefix+"/studies/{studyID}/psd", (*databaseScope).handleQueryMultiPSD)
	handle("GET "+prefix+"/studies/{studyID}/quality", (*databaseScope).handleQueryQuality)
	handle("POST "+prefix+"/studies/{studyID}/quality", (*databaseScope).handleAddQualityAnnotation)
	handle("POST "+prefix+"/studies/{studyID}/quality/scan", (*databaseScope).handleQualityScan)
	handle("GET "+prefix+"/studies/{studyID}/quality/score", (*databaseScope).handleQualityScore)
	handle("GET "+prefix+"/studies/{studyID}/quality/scores", (*databaseScope).handleQualityScores)
	handle("GET "+prefix+"/studies/{studyID}/channels/data", (*databaseScope).handleQueryMultiChannel)
	handle("GET "+prefix+"/studies/{studyID}/channels/{channelID}/data", (*databaseScope).handleQueryChannel)
	handle("POST "+prefix+"/studies/{studyID}/channels/{channelID}/data", (*databaseScope).handleWriteSample)
	handle("GET "+prefix+"/studies/{studyID}/channels/{channelID}/arrow", (*databaseScope).handleExportChannelArrow)
	handle("POST "+prefix+"/studies/{studyID}/batch", (*databaseScope).handleWriteBatch)

	handle("GET "+prefix+"/stats", (*databaseScope).handleStats)
	handle("GET "+prefix+"/admin/check", (*databaseScope).handleAdminCheck)
	handle("GET "+prefix+"/admin/check/jobs/{jobID}", (*databaseScope).handleAdminCheckJob)
	handle("GET "+prefix+"/admin/jobs", (*databaseScope).listAdminJobs)
	handle("POST "+prefix+"/admin/jobs", (*databaseScope).createAdminJob)
	handle("GET "+prefix+"/admin/jobs/{jobID}", (*databaseScope).getAdminJob)
	handle("DELETE "+prefix+"/admin/jobs/{jobID}", (*databaseScope).cancelAdminJob)
	handle("POST "+prefix+"/admin/compact", (*databaseScope).handleAdminCompact)
	handle("GET "+prefix+"/admin/tokens", (*databaseScope).listAPITokens)
	handle("POST "+prefix+"/admin/tokens", (*databaseScope).createAPIToken)
	handle("DELETE "+prefix+"/admin/tokens/{tokenID}", (*databaseScope).handleAdminTokenRevoke)
	handle("GET "+prefix+"/auth/nonce", (*databaseScope).handleAuthNonce)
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
	const prefix = "/api/v1/process/admin/debug/pprof"
	register := func(pattern string, handler http.HandlerFunc) {
		mux.HandleFunc(pattern, s.processAdminHandler(handler))
	}
	register("GET "+prefix+"/", pprof.Index)
	register("GET "+prefix+"/cmdline", pprof.Cmdline)
	register("GET "+prefix+"/profile", pprof.Profile)
	register("GET "+prefix+"/symbol", pprof.Symbol)
	register("POST "+prefix+"/symbol", pprof.Symbol)
	register("GET "+prefix+"/trace", pprof.Trace)
	register("GET "+prefix+"/{profile}", func(w http.ResponseWriter, r *http.Request) {
		pprof.Handler(r.PathValue("profile")).ServeHTTP(w, r)
	})
}
