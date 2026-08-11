package httpapi

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestLoginAttemptLimiterBlocksAndResets(t *testing.T) {
	limiter := newLoginAttemptLimiter()
	now := time.Date(2026, 8, 11, 12, 0, 0, 0, time.UTC)
	limiter.now = func() time.Time { return now }
	for range maxLoginFailures {
		require.True(t, limiter.allowed("192.0.2.10:1234", "admin"))
		limiter.failed("192.0.2.10:1234", "admin")
	}
	require.False(t, limiter.allowed("192.0.2.10:9999", "other-user"))
	require.True(t, limiter.allowed("192.0.2.11:9999", "admin"))
	now = now.Add(loginFailureWindow)
	require.True(t, limiter.allowed("192.0.2.10:1234", "admin"))
	limiter.failed("192.0.2.10:1234", "admin")
	limiter.succeeded("192.0.2.10:1234", "admin")
	require.True(t, limiter.allowed("192.0.2.10:1234", "admin"))
}

func TestLoginAttemptLimiterEvictsExpiredAndOldestEntries(t *testing.T) {
	limiter := newLoginAttemptLimiter()
	now := time.Date(2026, 8, 11, 12, 0, 0, 0, time.UTC)
	limiter.now = func() time.Time { return now }
	for i := 0; i < maxLoginLimitKeys; i++ {
		limiter.failures["old:"+time.Duration(i).String()] = loginFailure{count: 1, since: now}
	}
	limiter.failed("192.0.2.20:1234", "new-user")
	require.LessOrEqual(t, len(limiter.failures), maxLoginLimitKeys)
	require.True(t, limiter.allowed("192.0.2.21:1234", "another-user"))
	now = now.Add(loginFailureWindow)
	require.True(t, limiter.allowed("192.0.2.22:1234", "fresh-user"))
	require.Empty(t, limiter.failures)
}
