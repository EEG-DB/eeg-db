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
	l.removeExpired(now)
	keys := loginLimitKeys(remoteAddr, username)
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
	l.removeExpired(now)
	for _, key := range loginLimitKeys(remoteAddr, username) {
		if _, exists := l.failures[key]; !exists && len(l.failures) >= maxLoginLimitKeys {
			l.removeOldest()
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
	delete(l.failures, loginLimitKeys(remoteAddr, username)[1])
}

func (l *loginAttemptLimiter) removeExpired(now time.Time) {
	for key, failure := range l.failures {
		if now.Sub(failure.since) >= loginFailureWindow {
			delete(l.failures, key)
		}
	}
}

func (l *loginAttemptLimiter) removeOldest() {
	var oldestKey string
	var oldest time.Time
	for key, failure := range l.failures {
		if oldestKey == "" || failure.since.Before(oldest) {
			oldestKey, oldest = key, failure.since
		}
	}
	if oldestKey != "" {
		delete(l.failures, oldestKey)
	}
}

func loginLimitKeys(remoteAddr, username string) []string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	host = strings.TrimSpace(host)
	username = strings.ToLower(strings.TrimSpace(username))
	// The username bucket is scoped to the source address. A remote attacker
	// cannot lock an account for clients on other addresses.
	return []string{"ip:" + host, "pair:" + host + ":" + username}
}

func writeTooManyLoginAttempts(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "60")
	writeError(w, http.StatusTooManyRequests, "too many login attempts; try again later")
}
