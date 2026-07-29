package auth

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
)

type contextKey int

const principalKey contextKey = 1

// Principal is the authenticated caller attached to the request context.
type Principal struct {
	TokenID int64
	Name    string
	Role    Role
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
	ValidateProof(ctx context.Context, name string, nonce, proof []byte) (TokenRecord, error)
}

// HTTPMiddleware enforces proof-based auth when authentication is enabled.
func HTTPMiddleware(svc HTTPAuthenticator, next http.Handler) http.Handler {
	return httpMiddleware(svc, nil, next)
}

// HTTPMiddlewareForPermission enforces one explicit permission independently
// of HTTP path conventions.
func HTTPMiddlewareForPermission(svc HTTPAuthenticator, permission Permission, next http.Handler) http.Handler {
	return httpMiddleware(svc, &permission, next)
}

func httpMiddleware(svc HTTPAuthenticator, required *Permission, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if svc == nil || !svc.Enabled() {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/health" || strings.HasSuffix(r.URL.Path, "/auth/nonce") {
			next.ServeHTTP(w, r)
			return
		}

		if isPlaintextAuth(r) {
			writeUnauthorizedMsg(w, "plaintext token not allowed; use the database auth nonce endpoint and EEGDB-Proof")
			return
		}

		name, proof, err := extractProofAuth(r)
		if err != nil {
			writeUnauthorizedMsg(w, err.Error())
			return
		}
		nonceHex := strings.TrimSpace(r.Header.Get("X-EEGDB-Nonce"))
		nonce, err := hex.DecodeString(nonceHex)
		if err != nil || len(nonce) != NonceSize {
			writeUnauthorizedMsg(w, "missing or invalid X-EEGDB-Nonce")
			return
		}

		rec, err := svc.ValidateProof(r.Context(), name, nonce, proof)
		if err != nil {
			writeUnauthorized(w)
			return
		}
		permission := httpPermission(r.Method, r.URL.Path)
		if required != nil {
			permission = *required
		}
		if !Allows(rec.Role, permission) {
			writeForbidden(w)
			return
		}
		p := Principal{TokenID: rec.ID, Name: rec.Name, Role: rec.Role}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
	})
}

func isPlaintextAuth(r *http.Request) bool {
	if k := strings.TrimSpace(r.Header.Get("X-API-Key")); k != "" {
		return true
	}
	h := r.Header.Get("Authorization")
	return strings.HasPrefix(h, "Bearer ")
}

func extractProofAuth(r *http.Request) (name string, proof []byte, err error) {
	h := r.Header.Get("Authorization")
	const prefix = "EEGDB-Proof "
	if !strings.HasPrefix(h, prefix) {
		return "", nil, errMissingProof
	}
	rest := strings.TrimSpace(h[len(prefix):])
	colon := strings.Index(rest, ":")
	if colon <= 0 {
		return "", nil, errMissingProof
	}
	name = rest[:colon]
	proofHex := rest[colon+1:]
	proof, err = hex.DecodeString(proofHex)
	if err != nil || len(proof) != ProofSize {
		return "", nil, errInvalidProof
	}
	return name, proof, nil
}

var (
	errMissingProof = proofError("missing EEGDB-Proof authorization")
	errInvalidProof = proofError("invalid proof format")
)

type proofError string

func (e proofError) Error() string { return string(e) }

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
