package httpapi

import "net/http"

func (s *HTTPServer) acquireQuerySlot(w http.ResponseWriter) (release func(), ok bool) {
	if s.querySem == nil {
		return func() {}, true
	}
	select {
	case s.querySem <- struct{}{}:
		return func() { <-s.querySem }, true
	default:
		writeError(w, http.StatusTooManyRequests, "too many concurrent queries; retry later")
		return nil, false
	}
}
