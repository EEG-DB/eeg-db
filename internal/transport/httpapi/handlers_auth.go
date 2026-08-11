package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/auth"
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
	case strings.Contains(message, "not found"):
		writeError(w, http.StatusNotFound, message)
	case strings.Contains(message, "already"), strings.Contains(message, "last administrator"):
		writeError(w, http.StatusConflict, message)
	default:
		writeError(w, http.StatusBadRequest, message)
	}
}

func (s *HTTPServer) loginWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	if r.TLS == nil {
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
	if r.TLS == nil {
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

func changeOwnPasswordWithAccountService(w http.ResponseWriter, r *http.Request, service application.HTTPAuthService) {
	if r.TLS == nil {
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
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "signing_key_rotated"})
}
