package main

import (
	"bytes"
	"context"
	"testing"

	"github.com/EEG-DB/eeg-db/pkg/server"
	db "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/stretchr/testify/require"
)

func TestEnsureServerAuthReadyAcceptsAnyAdministratorAccount(t *testing.T) {
	databaseServer, err := server.OpenWithOptions(db.Options{DataDir: t.TempDir()}, server.ServerOptions{AuthEnabled: true})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	err = ensureServerAuthReady(context.Background(), databaseServer, nil)
	require.ErrorContains(t, err, "initial admin account is missing")
	require.NoError(t, databaseServer.CreateDatabase("lab"))
	accountAuth, err := databaseServer.AccountAuth()
	require.NoError(t, err)
	_, err = accountAuth.BootstrapAdmin(context.Background(), "default-admin", "default-admin-password")
	require.NoError(t, err)

	require.NoError(t, ensureServerAuthReady(context.Background(), databaseServer, nil))
}

func TestPromptInitialAdminCreatesRequestedAdministrator(t *testing.T) {
	databaseServer, err := server.OpenWithOptions(db.Options{DataDir: t.TempDir()}, server.ServerOptions{AuthEnabled: true})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	accountAuth, err := databaseServer.AccountAuth()
	require.NoError(t, err)
	passwords := [][]byte{[]byte("secure-password"), []byte("secure-password")}
	var output bytes.Buffer
	err = promptInitialAdmin(context.Background(), accountAuth, bytes.NewBufferString("qiushui\n"), &output, func() ([]byte, error) {
		require.Contains(t, output.String(), "Password requirements: 12-1024 bytes (UTF-8)")
		password := passwords[0]
		passwords = passwords[1:]
		return password, nil
	})
	require.NoError(t, err)
	require.Contains(t, output.String(), `Administrator "qiushui" created.`)
	_, _, err = accountAuth.Login(context.Background(), "qiushui", "secure-password")
	require.NoError(t, err)
}

func TestPromptInitialAdminRejectsPasswordMismatch(t *testing.T) {
	databaseServer, err := server.OpenWithOptions(db.Options{DataDir: t.TempDir()}, server.ServerOptions{AuthEnabled: true})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	accountAuth, err := databaseServer.AccountAuth()
	require.NoError(t, err)
	passwords := [][]byte{
		[]byte("secure-password"), []byte("different-password"),
		[]byte("secure-password"), []byte("different-password"),
		[]byte("secure-password"), []byte("different-password"),
	}
	err = promptInitialAdmin(context.Background(), accountAuth, bytes.NewBufferString("admin\nadmin\nadmin\n"), &bytes.Buffer{}, func() ([]byte, error) {
		password := passwords[0]
		passwords = passwords[1:]
		return password, nil
	})
	require.ErrorContains(t, err, "after 3 attempts")
}

func TestInvalidInitialPasswordSkipsConfirmation(t *testing.T) {
	var output bytes.Buffer
	err := promptInitialAdmin(t.Context(), nil, bytes.NewBufferString("\n\n\n"), &output, func() ([]byte, error) {
		require.Contains(t, output.String(), "one repeated character.\nAdministrator password: ")
		return []byte("short"), nil
	})
	require.ErrorContains(t, err, "after 3 attempts")
	require.NotContains(t, output.String(), "Confirm administrator password")
}
