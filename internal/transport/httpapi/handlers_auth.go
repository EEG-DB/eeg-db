package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/audit"
	"github.com/eegdb/eegdb/pkg/auth"
)

// listAPITokens godoc
// @Summary      List API tokens
// @Description  List token metadata without returning token secrets
// @Tags         auth
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/admin/tokens [get]
func (s *databaseScope) listAPITokens(w http.ResponseWriter, r *http.Request) {
	tokens, err := s.services.AuthService.ListTokens(r.Context())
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
	s.auditRequest(r, audit.ActionListTokens, "", map[string]interface{}{"count": len(out)})
	writeJSON(w, http.StatusOK, map[string]interface{}{"tokens": out})
}

// createAPIToken godoc
// @Summary      Create an API token
// @Description  Create a token and return its secret once
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        request  body  map[string]string  true  "Token name and role"
// @Success      201  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/admin/tokens [post]
func (s *databaseScope) createAPIToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		Role string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	plain, rec, err := s.services.AuthService.CreateToken(r.Context(), req.Name, auth.Role(req.Role))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.auditRequest(r, audit.ActionCreateToken, "", map[string]interface{}{
		"created_token_id": rec.ID, "created_token_name": rec.Name, "created_token_role": rec.Role,
	})
	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"id":    rec.ID,
		"name":  rec.Name,
		"role":  rec.Role,
		"token": plain,
	})
}

// handleAdminTokenRevoke godoc
// @Summary      Revoke an API token
// @Description  Revoke an API token by numeric ID
// @Tags         auth
// @Produce      json
// @Param        tokenID  path  int  true  "Token ID"
// @Success      200  {object}  map[string]string
// @Failure      400  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/admin/tokens/{tokenID} [delete]
func (s *databaseScope) handleAdminTokenRevoke(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("tokenID"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid token id")
		return
	}
	if err := s.services.AuthService.RevokeByID(r.Context(), id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.auditRequest(r, audit.ActionRevokeToken, "", map[string]interface{}{"revoked_token_id": id})
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

// handleAuthNonce godoc
// @Summary      Issue an authentication nonce
// @Description  Return a short-lived nonce for challenge-response authentication
// @Tags         auth
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/auth/nonce [get]
func (s *databaseScope) handleAuthNonce(w http.ResponseWriter, _ *http.Request) {
	writeAuthNonce(w, s.services.AuthService)
}

func writeAuthNonce(w http.ResponseWriter, svc application.HTTPAuthService) {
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
