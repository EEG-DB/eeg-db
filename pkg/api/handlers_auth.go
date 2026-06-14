package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb/pkg/auth"
)

// handleAdminTokens lists or creates API tokens (admin only).
func (s *Server) handleAdminTokens(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.listAPITokens(w, r)
	case http.MethodPost:
		s.createAPIToken(w, r)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) listAPITokens(w http.ResponseWriter, r *http.Request) {
	tokens, err := s.database.Auth().ListTokens()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	type row struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		Role      string `json:"role"`
		CreatedAt string `json:"created_at"`
		Revoked   bool   `json:"revoked"`
	}
	out := make([]row, 0, len(tokens))
	for _, t := range tokens {
		revoked := t.RevokedAt != nil
		out = append(out, row{
			ID:        t.ID,
			Name:      t.Name,
			Role:      string(t.Role),
			CreatedAt: t.CreatedAt.Format("2006-01-02T15:04:05Z"),
			Revoked:   revoked,
		})
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"tokens": out})
}

func (s *Server) createAPIToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		Role string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	plain, rec, err := s.database.Auth().CreateToken(req.Name, auth.Role(req.Role))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"id":    rec.ID,
		"name":  rec.Name,
		"role":  rec.Role,
		"token": plain,
	})
}

func (s *Server) handleAdminTokenRevoke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/admin/tokens/")
	id, err := strconv.ParseInt(strings.Trim(rest, "/"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid token id")
		return
	}
	if err := s.database.Auth().RevokeByID(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func (s *Server) handleAuthNonce(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	svc := s.database.Auth()
	if svc == nil || !svc.Enabled() {
		writeJSON(w, http.StatusOK, map[string]interface{}{"auth_enabled": false})
		return
	}
	nonce, err := svc.IssueNonce()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"auth_enabled": true,
		"nonce":        hexEncode(nonce),
		"ttl_sec":      60,
	})
}

func hexEncode(b []byte) string {
	const hexdigits = "0123456789abcdef"
	out := make([]byte, len(b)*2)
	for i, v := range b {
		out[i*2] = hexdigits[v>>4]
		out[i*2+1] = hexdigits[v&0x0f]
	}
	return string(out)
}
