package httpapi

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/ipallow"
)

type responseWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *responseWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *responseWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}

// loggingMiddleware logs each HTTP request with latency (category=perf).
func loggingMiddleware(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		wrapped := &responseWriter{ResponseWriter: w}

		next.ServeHTTP(wrapped, r)

		elapsed := time.Since(start)
		status := wrapped.status
		if status == 0 {
			status = http.StatusOK
		}

		args := []any{
			"category", "perf",
			"op", "http_request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", status,
			"bytes", wrapped.bytes,
			"duration_ms", elapsed.Milliseconds(),
			"remote", r.RemoteAddr,
		}

		if status >= 500 {
			log.Error("request failed", args...)
			return
		}

		if !common.PerfEnabled() {
			return
		}

		if elapsed >= common.SlowThreshold() {
			args = append(args, "slow", true)
			log.Warn("slow request", args...)
			return
		}

		if !common.PerfVerbose() {
			return
		}

		if common.DebugEnabled() {
			log.Debug("request", args...)
		} else {
			log.Info("request", args...)
		}
	})
}

// ipAllowMiddleware rejects requests from hosts not in the allowlist.
func ipAllowMiddleware(allow ipallow.List, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allow.HostAllowed(r.RemoteAddr) {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		next.ServeHTTP(w, r)
	})
}
