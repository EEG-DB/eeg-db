package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/auth"
)

// login godoc
// @Router /api/v1/databases/{databaseID}/auth/login [post]
func (s *databaseScope) login(w http.ResponseWriter, r *http.Request) {
	loginWithAccountService(w, r, s.services.AuthService)
}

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
	writeJSON(w, http.StatusOK, map[string]any{"access_token": token, "token_type": "Bearer", "expires_at": claims.ExpiresAt, "role": claims.Role})
}

// listUsers godoc
// @Router /api/v1/databases/{databaseID}/admin/users [get]
func (s *databaseScope) listUsers(w http.ResponseWriter, r *http.Request) {
	listUsersWithAccountService(w, r, s.services.AuthService)
}

func listUsersWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	users, err := service.ListUsers(r.Context())
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

// createUser godoc
// @Router /api/v1/databases/{databaseID}/admin/users [post]
func (s *databaseScope) createUser(w http.ResponseWriter, r *http.Request) {
	createUserWithAccountService(w, r, s.services.AuthService)
}

func createUserWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	if r.TLS == nil {
		writeError(w, http.StatusUpgradeRequired, "TLS is required for account management")
		return
	}
	var req struct {
		Username string    `json:"username"`
		Password string    `json:"password"`
		Role     auth.Role `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid JSON")
		return
	}
	user, err := service.CreateUser(r.Context(), req.Username, req.Password, req.Role)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, user)
}

// disableUser godoc
// @Router /api/v1/databases/{databaseID}/admin/users/{userID} [delete]
func (s *databaseScope) disableUser(w http.ResponseWriter, r *http.Request) {
	disableUserWithAccountService(w, r, s.services.AuthService)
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
