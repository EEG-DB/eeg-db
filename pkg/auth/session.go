package auth

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// Session binds a verified login to its database. TCP retains this identity
// after the handshake instead of storing the bearer token on the connection.
type Session struct {
	accounts   *AccountService
	claims     AccessClaims
	userID     int64
	databaseID string
	expires    time.Time
}

var errSessionExpired = errors.New("invalid or expired session")

// Revalidate checks account state, revocation and current database grants.
// Signing-key rotation revokes all sessions in the same transaction.
func (s *Session) Revalidate(ctx context.Context) (UserRecord, error) {
	if s == nil || s.databaseID == "" {
		return UserRecord{}, errSessionExpired
	}
	rec, err := s.accounts.validateSession(ctx, s.claims)
	if err != nil || rec.ID != s.userID {
		return UserRecord{}, errSessionExpired
	}
	return s.accounts.authorizeDatabase(ctx, rec, s.databaseID)
}

// IdleDeadline is per connection. Activity on another connection using
// the same login must not keep an abandoned socket open.
func (s *Session) IdleDeadline() time.Time {
	if s == nil {
		return time.Time{}
	}
	if s.claims.Version == 4 {
		return time.Unix(s.claims.ExpiresAt, 0)
	}
	if s.accounts.idleTimeout <= 0 {
		return time.Time{}
	}
	return time.Now().Add(s.accounts.idleTimeout)
}

func (s *Session) extend(ctx context.Context, previous time.Time) (time.Time, error) {
	now := time.Now().UTC()
	deadline := now.Add(s.accounts.idleTimeout)
	// Coalesce burst traffic into at most one deadline per second for
	// minute-scale timeouts. Round up so an active client never expires early.
	if s.accounts.idleTimeout >= time.Minute {
		deadline = deadline.Add(time.Second - time.Nanosecond).Truncate(time.Second)
	}
	if !deadline.After(previous) {
		return previous, nil
	}
	ok, err := s.accounts.users.ExtendSession(ctx, s.claims.SessionID, s.userID, s.claims.TokenVersion, now, deadline)
	if err != nil {
		return time.Time{}, err
	}
	if !ok {
		return time.Time{}, errSessionExpired
	}
	return deadline, nil
}

// BeginRequest runs only after authorization. The returned function starts a
// full idle interval at completion, including for a long query or stream.
func (s *Session) BeginRequest(ctx context.Context) (func(), error) {
	if s == nil || s.claims.Version == 4 || s.accounts.idleTimeout <= 0 {
		return func() {}, nil
	}
	deadline, err := s.extend(ctx, s.expires)
	if err != nil {
		return nil, err
	}
	interval := max(s.accounts.idleTimeout/2, time.Millisecond)
	done := make(chan struct{})
	// A short request only allocates a timer. Long-running work keeps the
	// session live even if another login concurrently purges expired rows.
	timer := time.AfterFunc(interval, func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			default:
			}
			if _, err := s.extend(ctx, deadline); err != nil {
				return
			}
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
	return func() {
		close(done)
		timer.Stop()
		if ctx.Err() != nil {
			return
		}
		if _, err := s.extend(ctx, deadline); err != nil && !errors.Is(err, errSessionExpired) {
			slog.Warn("session idle deadline update failed", "err", err)
		}
	}, nil
}
