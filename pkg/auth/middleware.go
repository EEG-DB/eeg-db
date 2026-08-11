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
}

// HTTPMiddlewareForPermission authenticates a request and enforces the
// permission selected by its HTTP transport route.
func HTTPMiddlewareForPermission(svc HTTPAuthenticator, permission Permission, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if svc == nil || !svc.Enabled() {
			next.ServeHTTP(w, r)
			return
		}

		var p Principal
		var err error
		if account, ok := svc.(interface {
			ValidateAccessToken(context.Context, string) (UserRecord, error)
		}); ok {
			token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
			if token == "" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
				writeUnauthorizedMsg(w, "missing Bearer access token")
				return
			}
			rec, e := account.ValidateAccessToken(r.Context(), token)
			err = e
			p = Principal{TokenID: rec.ID, Name: rec.Username, Role: rec.Role}
		} else {
			legacy, ok := svc.(interface {
				ValidateProof(context.Context, string, []byte, []byte) (TokenRecord, error)
			})
			if !ok {
				writeUnauthorized(w)
				return
			}
			name, proof, e := extractProofAuth(r)
			if e != nil {
				writeUnauthorizedMsg(w, e.Error())
				return
			}
			nonce, e := hex.DecodeString(strings.TrimSpace(r.Header.Get("X-EEGDB-Nonce")))
			if e != nil || len(nonce) != NonceSize {
				writeUnauthorizedMsg(w, "missing or invalid X-EEGDB-Nonce")
				return
			}
			rec, e := legacy.ValidateProof(r.Context(), name, nonce, proof)
			err = e
			p = Principal{TokenID: rec.ID, Name: rec.Name, Role: rec.Role}
		}
		if err != nil {
			writeUnauthorized(w)
			return
		}
		if !Allows(p.Role, permission) {
			writeForbidden(w)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
	})
}

func extractProofAuth(r *http.Request) (string, []byte, error) {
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
	proof, err := hex.DecodeString(rest[colon+1:])
	if err != nil || len(proof) != ProofSize {
		return "", nil, errInvalidProof
	}
	return rest[:colon], proof, nil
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
