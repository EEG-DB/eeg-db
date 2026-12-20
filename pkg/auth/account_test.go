package auth_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EEG-DB/eeg-db/pkg/accountstore"
	"github.com/EEG-DB/eeg-db/pkg/audit"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	"github.com/stretchr/testify/require"
)

func newAccountService(t *testing.T, ttl time.Duration) *auth.AccountService {
	t.Helper()
	store, err := accountstore.NewAccountStore(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	return auth.NewAccountService(store.UserRepository(), true, ttl)
}

func TestBootstrapAdminCreatesNamedAccountOnlyOnce(t *testing.T) {
	ctx := context.Background()
	service := newAccountService(t, time.Minute)
	admin, err := service.BootstrapAdmin(ctx, "root-admin", "correct-password")
	require.NoError(t, err)
	require.Equal(t, "root-admin", admin.Username)
	require.True(t, admin.IsAdmin)

	_, err = service.BootstrapAdmin(ctx, "other-admin", "another-password")
	require.ErrorContains(t, err, "already initialized")
	_, _, err = service.Login(ctx, "root-admin", "correct-password")
	require.NoError(t, err)
}

func TestGlobalAccountLoginAndDisable(t *testing.T) {
	ctx := context.Background()
	store, err := accountstore.NewAccountStore(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	service := auth.NewAccountService(store.UserRepository(), true, time.Minute)
	user, err := service.CreateUser(ctx, "lab-user", "correct-password", false)
	require.NoError(t, err)
	require.NoError(t, service.SetDatabasePermission(ctx, user.ID, "lab-a", auth.RoleWrite))

	token, claims, err := service.Login(ctx, "lab-user", "correct-password")
	require.NoError(t, err)
	require.Equal(t, 5, claims.Version)
	record, err := service.ValidateAccessTokenForDatabase(ctx, token, "lab-a")
	require.NoError(t, err)
	require.Equal(t, auth.RoleWrite, record.Role)
	record, err = service.ValidateAccessTokenForDatabase(ctx, token, "lab-b")
	require.NoError(t, err)
	require.Empty(t, record.Role)
	require.NoError(t, service.SetDatabasePermission(ctx, user.ID, "lab-b", auth.RoleRead))
	record, err = service.ValidateAccessTokenForDatabase(ctx, token, "lab-b")
	require.NoError(t, err)
	require.Equal(t, auth.RoleRead, record.Role)
	require.NoError(t, service.RevokeDatabasePermission(ctx, user.ID, "lab-b"))
	record, err = service.ValidateAccessTokenForDatabase(ctx, token, "lab-b")
	require.NoError(t, err)
	require.Empty(t, record.Role)
	users, err := service.ListUsers(ctx)
	require.NoError(t, err)
	require.Len(t, users, 1)
	require.Equal(t, []auth.DatabasePermission{{DatabaseID: "lab-a", Permission: auth.RoleWrite}}, users[0].Permissions)
	_, _, err = service.Login(ctx, "lab-user", "wrong-password")
	require.Error(t, err)

	unsignedSessionPayload, err := json.Marshal(map[string]any{
		"sub": "lab-user", "role": "write", "db": "lab-a", "exp": time.Now().Add(time.Minute).Unix(),
	})
	require.NoError(t, err)
	encoded := base64.RawURLEncoding.EncodeToString(unsignedSessionPayload)
	key, err := store.UserRepository().SessionSigningKey(ctx)
	require.NoError(t, err)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(encoded))
	sessionlessToken := encoded + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	_, err = service.ValidateAccessToken(ctx, sessionlessToken)
	require.ErrorContains(t, err, "invalid or expired")

	require.NoError(t, service.DisableUser(ctx, user.ID))
	_, err = service.ValidateAccessToken(ctx, token)
	require.ErrorContains(t, err, "invalid or expired")
	_, _, err = service.Login(ctx, "lab-user", "correct-password")
	require.Error(t, err)
}

func TestExpiredAccessTokenIsRejected(t *testing.T) {
	ctx := context.Background()
	service := newAccountService(t, time.Second)
	_, err := service.CreateUser(ctx, "short-lived", "correct-password", false)
	require.NoError(t, err)
	token, _, err := service.Login(ctx, "short-lived", "correct-password")
	require.NoError(t, err)
	time.Sleep(1100 * time.Millisecond)
	_, err = service.ValidateAccessToken(ctx, token)
	require.ErrorContains(t, err, "invalid or expired")
}

func TestPasswordAndSigningKeyChangesInvalidateTokens(t *testing.T) {
	ctx := context.Background()
	service := newAccountService(t, time.Minute)
	user, err := service.CreateUser(ctx, "password-user", "original-password", false)
	require.NoError(t, err)
	token, _, err := service.Login(ctx, user.Username, "original-password")
	require.NoError(t, err)
	require.NoError(t, service.ChangePassword(ctx, user.Username, "original-password", "replacement-password"))
	_, err = service.ValidateAccessToken(ctx, token)
	require.ErrorContains(t, err, "invalid or expired")
	_, _, err = service.Login(ctx, user.Username, "original-password")
	require.Error(t, err)
	token, _, err = service.Login(ctx, user.Username, "replacement-password")
	require.NoError(t, err)
	require.NoError(t, service.RotateSessionSigningKey(ctx))
	_, err = service.ValidateAccessToken(ctx, token)
	require.ErrorContains(t, err, "invalid or expired")
}

func TestSessionsCanBeListedAndRevokedIndependently(t *testing.T) {
	ctx := context.Background()
	service := newAccountService(t, time.Minute)
	user, err := service.CreateUser(ctx, "session-user", "correct-password", false)
	require.NoError(t, err)
	firstToken, firstClaims, err := service.Login(ctx, user.Username, "correct-password")
	require.NoError(t, err)
	secondToken, _, err := service.Login(ctx, user.Username, "correct-password")
	require.NoError(t, err)
	sessions, err := service.ListSessions(ctx, user.ID)
	require.NoError(t, err)
	require.Len(t, sessions, 2)
	require.NoError(t, service.RevokeSession(ctx, firstClaims.SessionID))
	_, err = service.ValidateAccessToken(ctx, firstToken)
	require.ErrorContains(t, err, "invalid or expired")
	_, err = service.ValidateAccessToken(ctx, secondToken)
	require.NoError(t, err)
}

func TestAdministratorRoleChangesInvalidateTokensAndPreserveLastAdmin(t *testing.T) {
	ctx := context.Background()
	service := newAccountService(t, time.Minute)
	first, err := service.CreateUser(ctx, "first-admin", "correct-password", true)
	require.NoError(t, err)
	user, err := service.CreateUser(ctx, "role-user", "correct-password", false)
	require.NoError(t, err)
	token, _, err := service.Login(ctx, user.Username, "correct-password")
	require.NoError(t, err)
	require.NoError(t, service.SetAdmin(ctx, user.ID, true))
	_, err = service.ValidateAccessToken(ctx, token)
	require.ErrorContains(t, err, "invalid or expired")
	require.NoError(t, service.SetAdmin(ctx, first.ID, false))
	require.ErrorIs(t, service.SetAdmin(ctx, user.ID, false), auth.ErrLastAdministrator)
}

func TestPasswordRejectsBlankAndRepeatedCharacters(t *testing.T) {
	service := newAccountService(t, time.Minute)
	_, err := service.CreateUser(context.Background(), "weak-user", "            ", false)
	require.ErrorIs(t, err, auth.ErrInvalidInput)
	_, err = service.CreateUser(context.Background(), "weak-user", "aaaaaaaaaaaa", false)
	require.ErrorIs(t, err, auth.ErrInvalidInput)
}

func TestDisabledAccountCanBeResetAndEnabled(t *testing.T) {
	ctx := context.Background()
	service := newAccountService(t, time.Minute)
	user, err := service.CreateUser(ctx, "recover-user", "original-password", false)
	require.NoError(t, err)
	require.NoError(t, service.DisableUser(ctx, user.ID))
	require.NoError(t, service.ResetPassword(ctx, user.ID, "replacement-password"))
	require.NoError(t, service.EnableUser(ctx, user.ID))
	_, _, err = service.Login(ctx, user.Username, "replacement-password")
	require.NoError(t, err)
}

func TestAccountSecurityOperationsAreAudited(t *testing.T) {
	ctx := context.Background()
	store, err := accountstore.NewAccountStore(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	var output bytes.Buffer
	service := auth.NewAccountService(store.UserRepository(), true, time.Minute)
	service.SetAuditLogger(audit.NewLogger(&output))
	user, err := service.CreateUser(ctx, "audit-user", "correct-password", false)
	require.NoError(t, err)
	_, _, err = service.Login(ctx, user.Username, "wrong-password")
	require.Error(t, err)
	require.NoError(t, service.SetDatabasePermission(ctx, user.ID, "lab", auth.RoleRead))
	require.Contains(t, output.String(), `"action":"account_create"`)
	require.Contains(t, output.String(), `"action":"account_login_failure"`)
	require.Contains(t, output.String(), `"action":"account_permission_grant"`)
}

func TestCannotDisableLastAdministrator(t *testing.T) {
	ctx := context.Background()
	service := newAccountService(t, time.Minute)
	first, err := service.CreateUser(ctx, "first-admin", "correct-password", true)
	require.NoError(t, err)
	require.ErrorContains(t, service.DisableUser(ctx, first.ID), "last administrator")
	_, err = service.CreateUser(ctx, "second-admin", "correct-password", true)
	require.NoError(t, err)
	require.NoError(t, service.DisableUser(ctx, first.ID))
}

func TestConcurrentDisablePreservesAnAdministrator(t *testing.T) {
	ctx := context.Background()
	service := newAccountService(t, time.Minute)
	first, err := service.CreateUser(ctx, "first-admin", "correct-password", true)
	require.NoError(t, err)
	second, err := service.CreateUser(ctx, "second-admin", "correct-password", true)
	require.NoError(t, err)

	var wait sync.WaitGroup
	wait.Add(2)
	for _, id := range []int64{first.ID, second.ID} {
		go func() {
			defer wait.Done()
			_ = service.DisableUser(ctx, id)
		}()
	}
	wait.Wait()
	admins, err := service.ActiveAdminCount(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, admins)
}

func TestSessionCredentialVersions(t *testing.T) {
	ctx := context.Background()
	store, err := accountstore.NewAccountStore(t.TempDir())
	require.NoError(t, err)
	defer store.Close()
	repo := store.UserRepository()
	service := auth.NewAccountService(repo, true, time.Minute)
	user, err := service.CreateUser(ctx, "version-user", "correct-password", false)
	require.NoError(t, err)
	token, claims, err := service.Login(ctx, user.Username, "correct-password")
	require.NoError(t, err)
	body, err := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[0])
	require.NoError(t, err)
	require.NotContains(t, string(body), `"exp":`)
	require.Positive(t, claims.ExpiresAt)
	key, err := repo.SessionSigningKey(ctx)
	require.NoError(t, err)
	legacy := func(until int64) string {
		c := claims
		c.Version, c.ExpiresAt = 4, until
		payload, err := json.Marshal(c)
		require.NoError(t, err)
		encoded := base64.RawURLEncoding.EncodeToString(payload)
		mac := hmac.New(sha256.New, key)
		_, _ = mac.Write([]byte(encoded))
		return encoded + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	}
	_, err = service.ValidateAccessToken(ctx, legacy(time.Now().Add(-time.Second).Unix()))
	require.Error(t, err)
	before, err := repo.SessionExpiry(ctx, claims.SessionID, user.ID)
	require.NoError(t, err)
	rec, err := service.ValidateAccessToken(ctx, legacy(claims.ExpiresAt))
	require.NoError(t, err)
	finish, err := rec.Session.BeginRequest(ctx)
	require.NoError(t, err)
	finish()
	after, err := repo.SessionExpiry(ctx, claims.SessionID, user.ID)
	require.NoError(t, err)
	require.Equal(t, before, after)
}
