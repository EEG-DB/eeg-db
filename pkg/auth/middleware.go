package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type contextKey int

const principalKey contextKey = 1
const auditMetadataKey contextKey = 2

type AuditMetadata struct {
	RemoteAddr string
	RequestID  string
}

func WithAuditMetadata(ctx context.Context, metadata AuditMetadata) context.Context {
	return context.WithValue(ctx, auditMetadataKey, metadata)
}

func auditMetadataFromContext(ctx context.Context) (AuditMetadata, bool) {
	metadata, ok := ctx.Value(auditMetadataKey).(AuditMetadata)
	return metadata, ok
}

// Principal is the authenticated caller attached to the request context.
type Principal struct {
	UserID    int64
	Username  string
	Role      Role
	SessionID string
}

// PrincipalFromContext returns the authenticated principal, if any.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey).(Principal)
	return p, ok
}

// HTTPAuthenticator is the authentication capability required by the HTTP
// middleware.
type HTTPAuthenticator interface {
	Enabled() bool
	ValidateAccessToken(context.Context, string) (UserRecord, error)
}

// HTTPMiddlewareForPermission authenticates a request and enforces the
// permission selected by its HTTP transport route.
func HTTPMiddlewareForPermission(svc HTTPAuthenticator, permission Permission, next http.Handler) http.Handler {
	return httpMiddleware(svc, permission, true, next)
}

// HTTPMiddlewareAuthenticated requires a valid account without imposing a role.
func HTTPMiddlewareAuthenticated(svc HTTPAuthenticator, next http.Handler) http.Handler {
	return httpMiddleware(svc, 0, false, next)
}

func httpMiddleware(svc HTTPAuthenticator, permission Permission, enforcePermission bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if svc == nil || !svc.Enabled() {
			next.ServeHTTP(w, r)
			return
		}

		header := r.Header.Get("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			writeUnauthorizedMsg(w, "missing Bearer access token")
			return
		}
		token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		if token == "" {
			writeUnauthorizedMsg(w, "missing Bearer access token")
			return
		}
		rec, err := svc.ValidateAccessToken(r.Context(), token)
		if err != nil {
			writeUnauthorized(w)
			return
		}
		p := Principal{UserID: rec.ID, Username: rec.Username, Role: rec.Role, SessionID: rec.SessionID}
		if enforcePermission && !Allows(p.Role, permission) {
			writeForbidden(w)
			return
		}
		finish, err := rec.Session.BeginRequest(r.Context())
		if err != nil {
			writeUnauthorized(w)
			return
		}
		defer finish()
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
	})
}

func writeUnauthorizedMsg(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": "unauthorized", "detail": msg})
}

func writeUnauthorized(w http.ResponseWriter) {
	writeUnauthorizedMsg(w, "unauthorized")
}

func writeForbidden(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte(`{"error":"forbidden"}`))
}
