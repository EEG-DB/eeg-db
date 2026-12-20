package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/EEG-DB/eeg-db/internal/application"
	"github.com/EEG-DB/eeg-db/pkg/auth"
)

const maxAccountRequestBodyBytes = 8 << 10

func decodeAccountJSON(w http.ResponseWriter, r *http.Request, target interface{}) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxAccountRequestBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			writeError(w, http.StatusBadRequest, "invalid JSON")
		}
		return false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeError(w, http.StatusBadRequest, "request body must contain one JSON object")
		return false
	}
	return true
}

func writeAccountError(w http.ResponseWriter, err error) {
	message := err.Error()
	switch {
	case errors.Is(err, auth.ErrUserNotFound), errors.Is(err, auth.ErrSessionNotFound), errors.Is(err, auth.ErrDatabasePermissionNotFound):
		writeError(w, http.StatusNotFound, message)
	case errors.Is(err, auth.ErrAlreadyExists), errors.Is(err, auth.ErrLastAdministrator):
		writeError(w, http.StatusConflict, message)
	case errors.Is(err, auth.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, message)
	default:
		writeError(w, http.StatusInternalServerError, "account operation failed")
	}
}

func logoutWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok || principal.SessionID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if err := service.RevokeSession(r.Context(), principal.SessionID); err != nil {
		writeAccountError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

func (s *HTTPServer) loginWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	if !secureRequest(r) {
		writeError(w, http.StatusUpgradeRequired, "TLS is required for password login")
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeAccountJSON(w, r, &req) {
		return
	}
	if !s.loginLimiter.allowed(r.RemoteAddr, req.Username) {
		writeTooManyLoginAttempts(w)
		return
	}
	select {
	case s.loginSem <- struct{}{}:
		defer func() { <-s.loginSem }()
	default:
		writeTooManyLoginAttempts(w)
		return
	}
	token, claims, err := service.Login(r.Context(), req.Username, req.Password)
	if err != nil {
		s.loginLimiter.failed(r.RemoteAddr, req.Username)
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	s.loginLimiter.succeeded(r.RemoteAddr, req.Username)
	writeJSON(w, http.StatusOK, map[string]any{"access_token": token, "token_type": "Bearer", "expires_at": claims.ExpiresAt})
}

func listUsersWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	users, err := service.ListUsers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "account operation failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func createUserWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	if !secureRequest(r) {
		writeError(w, http.StatusUpgradeRequired, "TLS is required for account management")
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		IsAdmin  bool   `json:"is_admin"`
	}
	if !decodeAccountJSON(w, r, &req) {
		return
	}
	user, err := service.CreateUser(r.Context(), req.Username, req.Password, req.IsAdmin)
	if err != nil {
		writeAccountError(w, err)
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
		writeAccountError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "disabled"})
}

func enableUserWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	id, err := strconv.ParseInt(r.PathValue("userID"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	if err := service.EnableUser(r.Context(), id); err != nil {
		writeAccountError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "enabled"})
}

func resetPasswordWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	if !secureRequest(r) {
		writeError(w, http.StatusUpgradeRequired, "TLS is required for account management")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("userID"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if !decodeAccountJSON(w, r, &req) {
		return
	}
	if err := service.ResetPassword(r.Context(), id, req.Password); err != nil {
		writeAccountError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "password_reset"})
}

func setRoleWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	id, err := accountUserID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		IsAdmin *bool `json:"is_admin"`
	}
	if !decodeAccountJSON(w, r, &req) {
		return
	}
	if req.IsAdmin == nil {
		writeError(w, http.StatusBadRequest, "is_admin is required")
		return
	}
	if err := service.SetAdmin(r.Context(), id, *req.IsAdmin); err != nil {
		writeAccountError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "role_updated", "is_admin": *req.IsAdmin})
}

func listSessionsWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	id, err := accountUserID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sessions, err := service.ListSessions(r.Context(), id)
	if err != nil {
		writeAccountError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func revokeSessionWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	if err := service.RevokeSession(r.Context(), r.PathValue("sessionID")); err != nil {
		writeAccountError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "session_revoked"})
}

func accountUserID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("userID"), 10, 64)
	if err != nil || id < 1 {
		return 0, fmt.Errorf("invalid user id")
	}
	return id, nil
}

func changeOwnPasswordWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	if !secureRequest(r) {
		writeError(w, http.StatusUpgradeRequired, "TLS is required for account management")
		return
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !decodeAccountJSON(w, r, &req) {
		return
	}
	if err := service.ChangePassword(r.Context(), principal.Username, req.CurrentPassword, req.NewPassword); err != nil {
		writeAccountError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "password_changed"})
}

func rotateSigningKeyWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	if err := service.RotateSessionSigningKey(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "account operation failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "signing_key_rotated"})
}
