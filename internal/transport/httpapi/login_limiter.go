package httpapi

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	maxConcurrentLogins = 4
	maxLoginFailures    = 5
	loginFailureWindow  = time.Minute
	maxLoginLimitKeys   = 10000
)

type loginFailure struct {
	count int
	since time.Time
}

type loginAttemptLimiter struct {
	mu       sync.Mutex
	failures map[string]loginFailure
	now      func() time.Time
}

func newLoginAttemptLimiter() *loginAttemptLimiter {
	return &loginAttemptLimiter{failures: make(map[string]loginFailure), now: time.Now}
}

func (l *loginAttemptLimiter) allowed(remoteAddr, username string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	keys := loginLimitKeys(remoteAddr, username)
	if len(l.failures) >= maxLoginLimitKeys {
		for _, key := range keys {
			if _, exists := l.failures[key]; !exists {
				return false
			}
		}
	}
	for _, key := range keys {
		failure := l.failures[key]
		if !failure.since.IsZero() && now.Sub(failure.since) < loginFailureWindow && failure.count >= maxLoginFailures {
			return false
		}
	}
	return true
}

func (l *loginAttemptLimiter) failed(remoteAddr, username string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.failures) >= maxLoginLimitKeys {
		for key, failure := range l.failures {
			if now.Sub(failure.since) >= loginFailureWindow {
				delete(l.failures, key)
			}
		}
	}
	for _, key := range loginLimitKeys(remoteAddr, username) {
		if _, exists := l.failures[key]; !exists && len(l.failures) >= maxLoginLimitKeys {
			continue
		}
		failure := l.failures[key]
		if failure.since.IsZero() || now.Sub(failure.since) >= loginFailureWindow {
			failure = loginFailure{since: now}
		}
		failure.count++
		l.failures[key] = failure
	}
}

func (l *loginAttemptLimiter) succeeded(remoteAddr, username string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	keys := loginLimitKeys(remoteAddr, username)
	delete(l.failures, keys[1])
}

func loginLimitKeys(remoteAddr, username string) []string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	host = strings.TrimSpace(host)
	username = strings.ToLower(strings.TrimSpace(username))
	return []string{"ip:" + host, "user:" + username}
}

func writeTooManyLoginAttempts(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "60")
	writeError(w, http.StatusTooManyRequests, "too many login attempts; try again later")
}
