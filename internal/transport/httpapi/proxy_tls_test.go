package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/EEG-DB/eeg-db/pkg/ipallow"
	"github.com/stretchr/testify/require"
)

func TestTLSProxyRequiresTrustedPeerAndSingleHTTPSHeader(t *testing.T) {
	proxies, err := ipallow.New([]string{"127.0.0.1"})
	require.NoError(t, err)
	handler := proxyTLSMiddleware(proxies, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.True(t, secureRequest(r))
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, tc := range []struct {
		peer   string
		proto  []string
		status int
	}{
		{"127.0.0.1:5555", []string{"https"}, 204},
		{"127.0.0.1:5555", nil, 426},
		{"127.0.0.1:5555", []string{"http"}, 426},
		{"127.0.0.1:5555", []string{"https", "http"}, 426},
		{"127.0.0.1:5555", []string{"https,http"}, 426},
		{"192.0.2.5:5555", []string{"https"}, 403},
	} {
		r := httptest.NewRequest(http.MethodPost, "http://localhost/api/v1/auth/login", nil)
		r.RemoteAddr = tc.peer
		r.Header.Set("X-Forwarded-For", "127.0.0.1")
		for _, value := range tc.proto {
			r.Header.Add("X-Forwarded-Proto", value)
		}
		require.False(t, secureRequest(r))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		require.Equal(t, tc.status, w.Code)
	}
}
