package httpapi

import (
	"net/http"
	"net/http/pprof"

	"github.com/EEG-DB/eeg-db/pkg/auth"
	httpSwagger "github.com/swaggo/http-swagger"
)

// registerRoutes registers infrastructure endpoints and the current API version.
func (s *HTTPServer) registerRoutes(mux *http.ServeMux, cfg HTTPServerConfig) {
	mux.HandleFunc("GET /swagger/", httpSwagger.WrapHandler)
	mux.HandleFunc("GET /health", handleHealth)
	if !cfg.MetricsDisabled {
		mux.HandleFunc("GET /metrics", s.processAdminHandler(s.handleMetrics))
	}
	mux.HandleFunc("GET /api/v1/process/admin/logging", s.processAdminHandler(s.getAdminLogging))
	mux.HandleFunc("PUT /api/v1/process/admin/logging", s.processAdminHandler(s.updateAdminLogging))
	mux.HandleFunc("PATCH /api/v1/process/admin/logging", s.processAdminHandler(s.updateAdminLogging))
	mux.HandleFunc("POST /api/v1/auth/login", s.accountLogin)
	mux.HandleFunc("POST /api/v1/auth/logout", s.processAuthenticatedHandler(s.accountLogout))
	mux.HandleFunc("PUT /api/v1/account/password", s.processAuthenticatedHandler(s.accountChangeOwnPassword))
	mux.HandleFunc("POST /api/v1/admin/auth/rotate-signing-key", s.accountAdminHandler(s.accountRotateSigningKey))
	mux.HandleFunc("GET /api/v1/admin/users", s.accountAdminHandler(s.accountListUsers))
	mux.HandleFunc("POST /api/v1/admin/users", s.accountAdminHandler(s.accountCreateUser))
	mux.HandleFunc("DELETE /api/v1/admin/users/{userID}", s.accountAdminHandler(s.accountDisableUser))
	mux.HandleFunc("POST /api/v1/admin/users/{userID}/enable", s.accountAdminHandler(s.accountEnableUser))
	mux.HandleFunc("PUT /api/v1/admin/users/{userID}/password", s.accountAdminHandler(s.accountResetPassword))
	mux.HandleFunc("PUT /api/v1/admin/users/{userID}/role", s.accountAdminHandler(s.accountSetRole))
	mux.HandleFunc("GET /api/v1/admin/users/{userID}/sessions", s.accountAdminHandler(s.accountListSessions))
	mux.HandleFunc("DELETE /api/v1/admin/sessions/{sessionID}", s.accountAdminHandler(s.accountRevokeSession))
	mux.HandleFunc("PUT /api/v1/admin/users/{userID}/permissions/{databaseID}", s.accountAdminHandler(s.accountSetDatabasePermission))
	mux.HandleFunc("DELETE /api/v1/admin/users/{userID}/permissions/{databaseID}", s.accountAdminHandler(s.accountRevokeDatabasePermission))
	if cfg.PprofEnabled {
		s.registerPprofRoutes(mux)
	}

	s.registerV1Routes(mux)
	s.registerDuplicateRoutes(mux)
	s.registerPersonRoutes(mux)
	s.registerAnnotationRoutes(mux)
	s.registerWindowRoutes(mux)
	s.registerDatasetRoutes(mux)
}

// registerV1Routes registers the current HTTP API.
// without method or path checks inside handlers.
func (s *HTTPServer) registerV1Routes(mux *http.ServeMux) {
	const prefix = "/api/v1/databases/{databaseID}"
	handle := func(pattern string, permission auth.Permission, handler databaseHandlerFunc) {
		mux.HandleFunc(pattern, s.databaseHandler(permission, handler))
	}

	handle("GET "+prefix+"/studies/search", auth.PermissionRead, (*databaseScope).handleSearchStudies)
	handle("GET "+prefix+"/studies", auth.PermissionRead, (*databaseScope).handleListStudies)
	handle("POST "+prefix+"/studies", auth.PermissionWrite, (*databaseScope).handleCreateStudy)
	handle("GET "+prefix+"/studies/{studyID}", auth.PermissionRead, (*databaseScope).handleGetStudy)
	handle("PATCH "+prefix+"/studies/{studyID}", auth.PermissionWrite, (*databaseScope).handleUpdateStudy)
	handle("DELETE "+prefix+"/studies/{studyID}", auth.PermissionWrite, (*databaseScope).handleDeleteStudy)

	handle("POST "+prefix+"/studies/{studyID}/export", auth.PermissionRead, (*databaseScope).handleExportEDF)
	handle("POST "+prefix+"/studies/{studyID}/flush", auth.PermissionWrite, (*databaseScope).handleFlushMemTable)
	handle("GET "+prefix+"/studies/{studyID}/events", auth.PermissionRead, (*databaseScope).handleReadEventsHTTP)
	handle("POST "+prefix+"/studies/{studyID}/events", auth.PermissionWrite, (*databaseScope).handleWriteEventsHTTP)
	handle("PUT "+prefix+"/studies/{studyID}/events", auth.PermissionWrite, (*databaseScope).handleReplaceEventsHTTP)
	handle("GET "+prefix+"/studies/{studyID}/trials", auth.PermissionRead, (*databaseScope).handleQueryTrials)
	handle("GET "+prefix+"/studies/{studyID}/epochs", auth.PermissionRead, (*databaseScope).handleQueryEpochs)
	handle("GET "+prefix+"/studies/{studyID}/erp", auth.PermissionRead, (*databaseScope).handleQueryERP)
	handle("GET "+prefix+"/studies/{studyID}/psd", auth.PermissionRead, (*databaseScope).handleQueryMultiPSD)
	handle("GET "+prefix+"/studies/{studyID}/quality", auth.PermissionRead, (*databaseScope).handleQueryQuality)
	handle("POST "+prefix+"/studies/{studyID}/quality", auth.PermissionWrite, (*databaseScope).handleAddQualityAnnotation)
	handle("PATCH "+prefix+"/studies/{studyID}/quality/{annotationID}", auth.PermissionWrite, (*databaseScope).handleUpdateQualityAnnotation)
	handle("DELETE "+prefix+"/studies/{studyID}/quality/{annotationID}", auth.PermissionWrite, (*databaseScope).handleDeleteQualityAnnotation)
	handle("POST "+prefix+"/studies/{studyID}/quality/scan", auth.PermissionWrite, (*databaseScope).handleQualityScan)
	handle("GET "+prefix+"/studies/{studyID}/quality/score", auth.PermissionRead, (*databaseScope).handleQualityScore)
	handle("GET "+prefix+"/studies/{studyID}/quality/scores", auth.PermissionRead, (*databaseScope).handleQualityScores)
	handle("GET "+prefix+"/studies/{studyID}/channels/data", auth.PermissionRead, (*databaseScope).handleQueryMultiChannel)
	handle("GET "+prefix+"/studies/{studyID}/channels/{channelID}/data", auth.PermissionRead, (*databaseScope).handleQueryChannel)
	handle("POST "+prefix+"/studies/{studyID}/channels/{channelID}/data", auth.PermissionWrite, (*databaseScope).handleWriteSample)
	handle("GET "+prefix+"/studies/{studyID}/channels/{channelID}/arrow", auth.PermissionRead, (*databaseScope).handleExportChannelArrow)
	handle("POST "+prefix+"/studies/{studyID}/batch", auth.PermissionWrite, (*databaseScope).handleWriteBatch)

	handle("GET "+prefix+"/stats", auth.PermissionRead, (*databaseScope).handleStats)
	handle("GET "+prefix+"/admin/check", auth.PermissionAdmin, (*databaseScope).handleAdminCheck)
	handle("GET "+prefix+"/admin/check/jobs/{jobID}", auth.PermissionAdmin, (*databaseScope).handleAdminCheckJob)
	handle("GET "+prefix+"/admin/jobs", auth.PermissionAdmin, (*databaseScope).listAdminJobs)
	handle("POST "+prefix+"/admin/jobs", auth.PermissionAdmin, (*databaseScope).createAdminJob)
	handle("GET "+prefix+"/admin/jobs/{jobID}", auth.PermissionAdmin, (*databaseScope).getAdminJob)
	handle("DELETE "+prefix+"/admin/jobs/{jobID}", auth.PermissionAdmin, (*databaseScope).cancelAdminJob)
	handle("POST "+prefix+"/admin/compact", auth.PermissionAdmin, (*databaseScope).handleAdminCompact)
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
