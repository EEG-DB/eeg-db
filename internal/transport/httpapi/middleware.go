package httpapi

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/EEG-DB/eeg-db/pkg/ipallow"
	"github.com/EEG-DB/eeg-db/pkg/logging"
	"github.com/EEG-DB/eeg-db/pkg/requestctx"
)

type observabilityConfig struct {
	accessLogEnabled      bool
	accessLogIncludeQuery bool
}

type httpMetrics struct {
	requests   atomic.Uint64
	errors     atomic.Uint64
	bytes      atomic.Uint64
	durationNS atomic.Uint64
	inflight   atomic.Int64
	mu         sync.RWMutex
	statuses   map[int]uint64
}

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
func (s *HTTPServer) loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		wrapped := &responseWriter{ResponseWriter: w}
		s.httpMetrics.inflight.Add(1)
		defer s.httpMetrics.inflight.Add(-1)

		next.ServeHTTP(wrapped, r)

		elapsed := time.Since(start)
		status := wrapped.status
		if status == 0 {
			status = http.StatusOK
		}

		baseArgs := []any{
			"op", "http_request",
			"request_id", requestctx.RequestID(r.Context()),
			"method", r.Method,
			"path", r.URL.Path,
			"status", status,
			"bytes", wrapped.bytes,
			"duration_ms", elapsed.Milliseconds(),
			"remote", r.RemoteAddr,
		}
		if s.observability.accessLogIncludeQuery && r.URL.RawQuery != "" {
			baseArgs = append(baseArgs, "query", r.URL.RawQuery)
		}
		s.httpMetrics.observe(status, wrapped.bytes, elapsed)

		if status >= 500 {
			errorArgs := append([]any{"category", "access"}, baseArgs...)
			s.logger.Error("request failed", errorArgs...)
		}

		if s.observability.accessLogEnabled {
			accessArgs := append([]any{"category", "access", "protocol", "http"}, baseArgs...)
			s.accessLogger.Info("http access", accessArgs...)
		}

		if logging.PerfEnabled() && elapsed >= logging.SlowThreshold() {
			perfArgs := append([]any{"category", "perf", "protocol", "http"}, baseArgs...)
			perfArgs = append(perfArgs, "slow", true)
			s.logger.Warn("slow request", perfArgs...)
		} else if logging.PerfEnabled() && logging.PerfVerbose() {
			perfArgs := append([]any{"category", "perf", "protocol", "http"}, baseArgs...)
			if logging.DebugEnabled() {
				s.logger.Debug("request", perfArgs...)
			} else {
				s.logger.Info("request", perfArgs...)
			}
		}

	})
}

func requestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get("X-Request-ID"))
		if id == "" || len(id) > 128 {
			id = logging.NewTraceID()
		}
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(requestctx.WithRequestID(r.Context(), id)))
	})
}

func (m *httpMetrics) observe(status, bytes int, elapsed time.Duration) {
	m.requests.Add(1)
	m.bytes.Add(uint64(max(bytes, 0)))
	m.durationNS.Add(uint64(elapsed))
	if status >= 500 {
		m.errors.Add(1)
	}
	m.mu.Lock()
	if m.statuses == nil {
		m.statuses = make(map[int]uint64)
	}
	m.statuses[status]++
	m.mu.Unlock()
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
