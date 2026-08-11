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
