package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/EEG-DB/eeg-db/pkg/ipallow"
)

type proxyTLSKey struct{}

func secureRequest(r *http.Request) bool {
	return r.TLS != nil || r.Context().Value(proxyTLSKey{}) == true
}

// Only the directly connected proxy may attest to HTTPS. It must overwrite
// any client-supplied header. Never infer trust from X-Forwarded-For.
func proxyTLSMiddleware(proxies ipallow.List, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !proxies.Enabled() || !proxies.HostAllowed(r.RemoteAddr) {
			writeError(w, http.StatusForbidden, "untrusted proxy")
			return
		}
		proto := r.Header.Values("X-Forwarded-Proto")
		if len(proto) != 1 || !strings.EqualFold(proto[0], "https") {
			writeError(w, http.StatusUpgradeRequired, "HTTPS required at proxy")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), proxyTLSKey{}, true)))
	})
}
