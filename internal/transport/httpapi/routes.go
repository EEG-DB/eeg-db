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
	const prefix = "/api/v1/databases/{databaseID}"
	handle := func(pattern string, handler databaseHandlerFunc) {
		mux.HandleFunc(pattern, s.databaseHandler(handler))
	}

	handle("POST "+prefix+"/import/edf", (*HTTPServer).handleImportEDF)

	handle("GET "+prefix+"/studies/search", (*HTTPServer).handleSearchStudies)
	handle("GET "+prefix+"/studies", (*HTTPServer).handleListStudies)
	handle("POST "+prefix+"/studies", (*HTTPServer).handleCreateStudy)
	handle("GET "+prefix+"/studies/{studyID}", (*HTTPServer).handleGetStudy)
	handle("PUT "+prefix+"/studies/{studyID}", (*HTTPServer).handleUpdateStudy)
	handle("DELETE "+prefix+"/studies/{studyID}", (*HTTPServer).handleDeleteStudy)

	handle("POST "+prefix+"/studies/{studyID}/export", (*HTTPServer).handleExportEDF)
	handle("POST "+prefix+"/studies/{studyID}/flush", (*HTTPServer).handleFlushMemTable)
	handle("GET "+prefix+"/studies/{studyID}/events", (*HTTPServer).handleReadEventsHTTP)
	handle("POST "+prefix+"/studies/{studyID}/events", (*HTTPServer).handleWriteEventsHTTP)
	handle("GET "+prefix+"/studies/{studyID}/trials", (*HTTPServer).handleQueryTrials)
	handle("GET "+prefix+"/studies/{studyID}/epochs", (*HTTPServer).handleQueryEpochs)
	handle("GET "+prefix+"/studies/{studyID}/erp", (*HTTPServer).handleQueryERP)
	handle("GET "+prefix+"/studies/{studyID}/psd", (*HTTPServer).handleQueryMultiPSD)
	handle("GET "+prefix+"/studies/{studyID}/quality", (*HTTPServer).handleQueryQuality)
	handle("POST "+prefix+"/studies/{studyID}/quality", (*HTTPServer).handleAddQualityAnnotation)
	handle("POST "+prefix+"/studies/{studyID}/quality/scan", (*HTTPServer).handleQualityScan)
	handle("GET "+prefix+"/studies/{studyID}/quality/score", (*HTTPServer).handleQualityScore)
	handle("GET "+prefix+"/studies/{studyID}/quality/scores", (*HTTPServer).handleQualityScores)
	handle("GET "+prefix+"/studies/{studyID}/channels/data", (*HTTPServer).handleQueryMultiChannel)
	handle("GET "+prefix+"/studies/{studyID}/channels/{channelID}/data", (*HTTPServer).handleQueryChannel)
	handle("POST "+prefix+"/studies/{studyID}/channels/{channelID}/data", (*HTTPServer).handleWriteSample)
	handle("GET "+prefix+"/studies/{studyID}/channels/{channelID}/arrow", (*HTTPServer).handleExportChannelArrow)
	handle("POST "+prefix+"/studies/{studyID}/batch", (*HTTPServer).handleWriteBatch)

	handle("GET "+prefix+"/stats", (*HTTPServer).handleStats)
	handle("GET "+prefix+"/admin/logging", (*HTTPServer).getAdminLogging)
	handle("PUT "+prefix+"/admin/logging", (*HTTPServer).updateAdminLogging)
	handle("PATCH "+prefix+"/admin/logging", (*HTTPServer).updateAdminLogging)
	handle("GET "+prefix+"/admin/check", (*HTTPServer).handleAdminCheck)
	handle("GET "+prefix+"/admin/check/jobs/{jobID}", (*HTTPServer).handleAdminCheckJob)
	handle("GET "+prefix+"/admin/jobs", (*HTTPServer).listAdminJobs)
	handle("POST "+prefix+"/admin/jobs", (*HTTPServer).createAdminJob)
	handle("GET "+prefix+"/admin/jobs/{jobID}", (*HTTPServer).getAdminJob)
	handle("DELETE "+prefix+"/admin/jobs/{jobID}", (*HTTPServer).cancelAdminJob)
	handle("POST "+prefix+"/admin/compact", (*HTTPServer).handleAdminCompact)
	handle("GET "+prefix+"/admin/tokens", (*HTTPServer).listAPITokens)
	handle("POST "+prefix+"/admin/tokens", (*HTTPServer).createAPIToken)
	handle("DELETE "+prefix+"/admin/tokens/{tokenID}", (*HTTPServer).handleAdminTokenRevoke)
	handle("GET "+prefix+"/auth/nonce", (*HTTPServer).handleAuthNonce)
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
	const prefix = "/api/v1/databases/{databaseID}/admin/debug/pprof"
	register := func(pattern string, handler http.HandlerFunc) {
		mux.HandleFunc(pattern, s.databaseHandler(func(_ *HTTPServer, w http.ResponseWriter, r *http.Request) {
			handler(w, r)
		}))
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
