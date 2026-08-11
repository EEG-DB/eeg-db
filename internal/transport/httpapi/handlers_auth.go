package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/eegdb/eegdb/internal/application"
)

func loginWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	if r.TLS == nil {
		writeError(w, http.StatusUpgradeRequired, "TLS is required for password login")
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	token, claims, err := service.Login(r.Context(), req.Username, req.Password)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"access_token": token, "token_type": "Bearer", "expires_at": claims.ExpiresAt})
}

func listUsersWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	users, err := service.ListUsers(r.Context())
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func createUserWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	if r.TLS == nil {
		writeError(w, http.StatusUpgradeRequired, "TLS is required for account management")
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		IsAdmin  bool   `json:"is_admin"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid JSON")
		return
	}
	user, err := service.CreateUser(r.Context(), req.Username, req.Password, req.IsAdmin)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, user)
}

func disableUserWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	id, err := strconv.ParseInt(r.PathValue("userID"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, 400, "invalid user id")
		return
	}
	if err := service.DisableUser(r.Context(), id); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "disabled"})
}
