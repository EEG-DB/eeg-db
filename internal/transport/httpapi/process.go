package httpapi

import (
	"net/http"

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
		auth.HTTPMiddlewareForPermissionWithGlobalAdmin(
			lease.Services.AuthService,
			lease.Services.GlobalAdminAuth,
			auth.PermissionAdmin,
			next,
		).ServeHTTP(w, r)
	}
}

func (s *HTTPServer) withProcessAuth(w http.ResponseWriter, action func(authService application.HTTPAuthService)) {
	lease, err := s.serviceResolver.AcquireProcess()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	defer lease.Release()
	action(lease.Services.AuthService)
}

// processLogin godoc
// @Summary Log in to the process administrator scope
// @Tags process-auth
// @Accept json
// @Produce json
// @Router /api/v1/process/auth/login [post]
func (s *HTTPServer) processLogin(w http.ResponseWriter, r *http.Request) {
	s.withProcessAuth(w, func(service application.HTTPAuthService) { loginWithAccountService(w, r, service) })
}

// processListUsers godoc
// @Summary List process accounts
// @Tags process-auth
// @Produce json
// @Security BearerAuth
// @Router /api/v1/process/admin/users [get]
func (s *HTTPServer) processListUsers(w http.ResponseWriter, r *http.Request) {
	s.withProcessAuth(w, func(service application.HTTPAuthService) { listUsersWithAccountService(w, r, service) })
}

// processCreateUser godoc
// @Summary Create a process account
// @Tags process-auth
// @Accept json
// @Produce json
// @Security BearerAuth
// @Router /api/v1/process/admin/users [post]
func (s *HTTPServer) processCreateUser(w http.ResponseWriter, r *http.Request) {
	s.withProcessAuth(w, func(service application.HTTPAuthService) { createUserWithAccountService(w, r, service) })
}

// processDisableUser godoc
// @Summary Disable a process account
// @Tags process-auth
// @Produce json
// @Security BearerAuth
// @Router /api/v1/process/admin/users/{userID} [delete]
func (s *HTTPServer) processDisableUser(w http.ResponseWriter, r *http.Request) {
	s.withProcessAuth(w, func(service application.HTTPAuthService) { disableUserWithAccountService(w, r, service) })
}
