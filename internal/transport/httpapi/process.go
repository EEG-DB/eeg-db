package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/auth"
)

func (s *HTTPServer) processAdminHandler(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lease, err := s.serviceResolver.AcquireProcess()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		defer lease.Release()
		auth.HTTPMiddlewareForPermission(
			lease.Services.AuthService,
			auth.PermissionAdmin,
			next,
		).ServeHTTP(w, r)
	}
}

func (s *HTTPServer) withAccountAuth(w http.ResponseWriter, action func(authService application.HTTPAuthService)) {
	lease, err := s.serviceResolver.AcquireProcess()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	defer lease.Release()
	action(lease.Services.AuthService)
}

// accountLogin godoc
// @Summary Log in with a global account
// @Tags auth
// @Accept json
// @Produce json
// @Router /api/v1/auth/login [post]
func (s *HTTPServer) accountLogin(w http.ResponseWriter, r *http.Request) {
	s.withAccountAuth(w, func(service application.HTTPAuthService) { loginWithAccountService(w, r, service) })
}

// accountListUsers godoc
// @Summary List global accounts
// @Tags auth
// @Produce json
// @Security BearerAuth
// @Router /api/v1/admin/users [get]
func (s *HTTPServer) accountListUsers(w http.ResponseWriter, r *http.Request) {
	s.withAccountAuth(w, func(service application.HTTPAuthService) { listUsersWithAccountService(w, r, service) })
}

// accountCreateUser godoc
// @Summary Create a global account
// @Tags auth
// @Accept json
// @Produce json
// @Security BearerAuth
// @Router /api/v1/admin/users [post]
func (s *HTTPServer) accountCreateUser(w http.ResponseWriter, r *http.Request) {
	s.withAccountAuth(w, func(service application.HTTPAuthService) { createUserWithAccountService(w, r, service) })
}

// accountDisableUser godoc
// @Summary Disable a global account
// @Tags auth
// @Produce json
// @Security BearerAuth
// @Router /api/v1/admin/users/{userID} [delete]
func (s *HTTPServer) accountDisableUser(w http.ResponseWriter, r *http.Request) {
	s.withAccountAuth(w, func(service application.HTTPAuthService) { disableUserWithAccountService(w, r, service) })
}

// accountSetDatabasePermission godoc
// @Summary Grant or replace a user's database permission
// @Tags auth
// @Accept json
// @Produce json
// @Security BearerAuth
// @Router /api/v1/admin/users/{userID}/permissions/{databaseID} [put]
func (s *HTTPServer) accountSetDatabasePermission(w http.ResponseWriter, r *http.Request) {
	userID, databaseID, ok := s.permissionTarget(w, r)
	if !ok {
		return
	}
	var req struct {
		Permission auth.Role `json:"permission"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	s.withAccountAuth(w, func(service application.HTTPAuthService) {
		if err := service.SetDatabasePermission(r.Context(), userID, databaseID, req.Permission); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, auth.DatabasePermission{DatabaseID: databaseID, Permission: req.Permission})
	})
}

// accountRevokeDatabasePermission godoc
// @Summary Revoke a user's database permission
// @Tags auth
// @Produce json
// @Security BearerAuth
// @Router /api/v1/admin/users/{userID}/permissions/{databaseID} [delete]
func (s *HTTPServer) accountRevokeDatabasePermission(w http.ResponseWriter, r *http.Request) {
	userID, databaseID, ok := s.permissionTarget(w, r)
	if !ok {
		return
	}
	s.withAccountAuth(w, func(service application.HTTPAuthService) {
		if err := service.RevokeDatabasePermission(r.Context(), userID, databaseID); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
	})
}

func (s *HTTPServer) permissionTarget(w http.ResponseWriter, r *http.Request) (int64, string, bool) {
	userID, err := strconv.ParseInt(r.PathValue("userID"), 10, 64)
	if err != nil || userID < 1 {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return 0, "", false
	}
	databaseID := r.PathValue("databaseID")
	names, err := s.serviceResolver.ListDatabases()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return 0, "", false
	}
	for _, name := range names {
		if name == databaseID {
			return userID, databaseID, true
		}
	}
	writeError(w, http.StatusNotFound, "database not found")
	return 0, "", false
}
