package main

import (
	"os"
	"testing"
	"time"

	"github.com/EEG-DB/eeg-db/pkg/accountstore"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	"github.com/stretchr/testify/require"
)

func TestOfflineReset(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	getenv := func(string) string { return "" }
	cmd, err := parseCLI([]string{"user", "reset-password", "root", "--password-stdin"}, getenv)
	require.NoError(t, err)
	require.Equal(t, userReset, cmd.userAction)
	require.True(t, cmd.passwordStdin)
	_, err = parseCLI([]string{"user", "reset-password", "root", "--password", "secret"}, getenv)
	require.Error(t, err)
	require.ErrorIs(t, resetOffline(ctx, dir, cmd, nil), os.ErrNotExist)
	store, err := accountstore.NewAccountStore(dir)
	require.NoError(t, err)
	svc := auth.NewAccountService(store.UserRepository(), true, time.Hour)
	admin, err := svc.BootstrapAdmin(ctx, "root", "original-password")
	require.NoError(t, err)
	token, _, err := svc.Login(ctx, "root", "original-password")
	require.NoError(t, err)
	require.ErrorContains(t, resetOffline(ctx, dir, cmd, nil), "cannot lock accounts")
	require.NoError(t, store.Close())

	input, w, err := os.Pipe()
	require.NoError(t, err)
	original := os.Stdin
	os.Stdin = input
	defer func() { os.Stdin = original; input.Close() }()
	_, err = w.WriteString("replacement-password\n")
	require.NoError(t, err)
	require.NoError(t, w.Close())
	require.NoError(t, resetOffline(ctx, dir, cmd, nil))

	store, err = accountstore.NewAccountStore(dir)
	require.NoError(t, err)
	defer store.Close()
	svc = auth.NewAccountService(store.UserRepository(), true, time.Hour)
	_, err = svc.ValidateAccessToken(ctx, token)
	require.Error(t, err)
	_, _, err = svc.Login(ctx, "root", "original-password")
	require.Error(t, err)
	fresh, _, err := svc.Login(ctx, "root", "replacement-password")
	require.NoError(t, err)
	user, err := svc.ValidateAccessToken(ctx, fresh)
	require.NoError(t, err)
	require.Equal(t, admin.ID, user.ID)
	require.True(t, user.IsAdmin)
}
