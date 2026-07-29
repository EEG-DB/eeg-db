package httpapi

import (
	"net/http"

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

// handleProcessAuthNonce godoc
// @Summary      Issue a process-admin authentication nonce
// @Description  Return a nonce from the default database, which owns process-administrator credentials
// @Tags         process-admin
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Router       /api/v1/process/auth/nonce [get]
func (s *HTTPServer) handleProcessAuthNonce(w http.ResponseWriter, _ *http.Request) {
	lease, err := s.serviceResolver.AcquireProcess()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	defer lease.Release()
	writeAuthNonce(w, lease.Services.AuthService)
}
