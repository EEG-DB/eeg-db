package main

import (
	"context"
	"testing"

	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/server"
	"github.com/stretchr/testify/require"
)

func TestEnsureServerAuthReadyAcceptsAnyAdministratorAccount(t *testing.T) {
	databaseServer, err := server.Open(db.Options{
		DataDir:     t.TempDir(),
		AuthEnabled: true,
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	err = ensureServerAuthReady(context.Background(), databaseServer)
	require.ErrorContains(t, err, "no administrator account")
	require.NoError(t, databaseServer.CreateDatabase("lab"))
	accountAuth, err := databaseServer.AccountAuth()
	require.NoError(t, err)
	_, err = accountAuth.CreateUser(
		context.Background(), "default-admin", "default-admin-password", true,
	)
	require.NoError(t, err)

	require.NoError(t, ensureServerAuthReady(context.Background(), databaseServer))
}
