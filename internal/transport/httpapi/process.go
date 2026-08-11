package httpapi

import (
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

func (s *HTTPServer) accountAdminHandler(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lease, err := s.serviceResolver.AcquireProcess()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		defer lease.Release()
		if lease.Services.AuthService == nil || !lease.Services.AuthService.Enabled() {
			writeError(w, http.StatusServiceUnavailable, "account management requires authentication to be enabled")
			return
		}
		auth.HTTPMiddlewareForPermission(lease.Services.AuthService, auth.PermissionAdmin, next).ServeHTTP(w, r)
	}
}

func (s *HTTPServer) processAuthenticatedHandler(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lease, err := s.serviceResolver.AcquireProcess()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		defer lease.Release()
		if lease.Services.AuthService == nil || !lease.Services.AuthService.Enabled() {
			writeError(w, http.StatusServiceUnavailable, "account management requires authentication to be enabled")
			return
		}
		auth.HTTPMiddlewareAuthenticated(lease.Services.AuthService, next).ServeHTTP(w, r)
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
	s.withAccountAuth(w, func(service application.HTTPAuthService) {
		if service == nil || !service.Enabled() {
			writeError(w, http.StatusServiceUnavailable, "authentication is disabled")
			return
		}
		s.loginWithAccountService(w, r, service)
	})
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

// accountEnableUser godoc
// @Summary Enable a disabled global account
// @Tags auth
// @Security BearerAuth
// @Router /api/v1/admin/users/{userID}/enable [post]
func (s *HTTPServer) accountEnableUser(w http.ResponseWriter, r *http.Request) {
	s.withAccountAuth(w, func(service application.HTTPAuthService) { enableUserWithAccountService(w, r, service) })
}

// accountResetPassword godoc
// @Summary Reset a global account password
// @Tags auth
// @Accept json
// @Security BearerAuth
// @Router /api/v1/admin/users/{userID}/password [put]
func (s *HTTPServer) accountResetPassword(w http.ResponseWriter, r *http.Request) {
	s.withAccountAuth(w, func(service application.HTTPAuthService) { resetPasswordWithAccountService(w, r, service) })
}

// accountChangeOwnPassword godoc
// @Summary Change the authenticated account password
// @Tags auth
// @Accept json
// @Security BearerAuth
// @Router /api/v1/account/password [put]
func (s *HTTPServer) accountChangeOwnPassword(w http.ResponseWriter, r *http.Request) {
	s.withAccountAuth(w, func(service application.HTTPAuthService) { changeOwnPasswordWithAccountService(w, r, service) })
}

// accountRotateSigningKey godoc
// @Summary Rotate the access-token signing key
// @Tags auth
// @Security BearerAuth
// @Router /api/v1/admin/auth/rotate-signing-key [post]
func (s *HTTPServer) accountRotateSigningKey(w http.ResponseWriter, r *http.Request) {
	s.withAccountAuth(w, func(service application.HTTPAuthService) { rotateSigningKeyWithAccountService(w, r, service) })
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
	if !decodeAccountJSON(w, r, &req) {
		return
	}
	s.withAccountAuth(w, func(service application.HTTPAuthService) {
		if err := service.SetDatabasePermission(r.Context(), userID, databaseID, req.Permission); err != nil {
			writeAccountError(w, err)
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
			writeAccountError(w, err)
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
