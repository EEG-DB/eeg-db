package auth_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/meta"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServiceHonorsCanceledContext(t *testing.T) {
	svc := openTestAuth(t, true)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, _, err := svc.CreateToken(ctx, "canceled", auth.RoleRead)

	require.Error(t, err)
	assert.True(t, errors.Is(err, context.Canceled), err)
}

func openTestAuth(t *testing.T, enabled bool) *auth.Service {
	t.Helper()
	dir := t.TempDir()
	store, err := meta.NewStore(filepath.Join(dir, "meta"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	return auth.NewService(store.TokenRepository(), enabled)
}

func TestCreateValidateRevokeProof(t *testing.T) {
	svc := openTestAuth(t, true)
	plain, rec, err := svc.CreateToken(context.Background(), "uploader", auth.RoleWrite)
	require.NoError(t, err)
	assert.True(t, stringsHasPrefix(plain, "eegdb_"))

	nonce, err := svc.IssueNonce()
	require.NoError(t, err)
	proof := auth.ClientProof(plain, nonce)

	got, err := svc.ValidateProof(context.Background(), "uploader", nonce, proof[:])
	require.NoError(t, err)
	assert.Equal(t, rec.ID, got.ID)
	assert.Equal(t, "uploader", got.Name)

	require.NoError(t, svc.RevokeByID(context.Background(), rec.ID))
	nonce2, err := svc.IssueNonce()
	require.NoError(t, err)
	proof2 := auth.ClientProof(plain, nonce2)
	_, err = svc.ValidateProof(context.Background(), "uploader", nonce2, proof2[:])
	assert.Error(t, err)
}

func TestValidateTCPProof(t *testing.T) {
	svc := openTestAuth(t, true)
	plain, _, err := svc.CreateToken(context.Background(), "tcp-user", auth.RoleWrite)
	require.NoError(t, err)

	nonce, err := auth.NewSessionNonce()
	require.NoError(t, err)
	proof := auth.ClientProof(plain, nonce)
	_, err = svc.ValidateTCPProof(context.Background(), "tcp-user", nonce, proof[:])
	require.NoError(t, err)
}

func TestAllowsRoles(t *testing.T) {
	assert.True(t, auth.Allows(auth.RoleRead, "GET", "/api/v1/studies"))
	assert.False(t, auth.Allows(auth.RoleRead, "POST", "/api/v1/studies"))
	assert.True(t, auth.Allows(auth.RoleWrite, "POST", "/api/v1/studies"))
	assert.False(t, auth.Allows(auth.RoleWrite, "POST", "/api/v1/admin/compact"))
	assert.True(t, auth.Allows(auth.RoleAdmin, "POST", "/api/v1/admin/compact"))
	assert.False(t, auth.Allows(auth.RoleWrite, "POST", "/api/v1/databases/lab/admin/compact"))
	assert.True(t, auth.Allows(auth.RoleWrite, "POST", "/api/v1/databases/lab/studies"))
}

func stringsHasPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}
