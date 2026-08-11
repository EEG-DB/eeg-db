package main

import (
	"context"
	"testing"

	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/server"
	"github.com/stretchr/testify/require"
)

func TestEnsureServerAuthReadyChecksProcessAndEveryDatabase(t *testing.T) {
	databaseServer, err := server.Open(db.Options{
		DataDir:     t.TempDir(),
		AuthEnabled: true,
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	err = ensureServerAuthReady(context.Background(), databaseServer)
	require.ErrorContains(t, err, "process")
	processAuth, err := databaseServer.ProcessAuth()
	require.NoError(t, err)
	_, err = processAuth.CreateUser(context.Background(), "process-admin", "process-admin-password", auth.RoleAdmin)
	require.NoError(t, err)
	require.NoError(t, databaseServer.CreateDatabase("lab"))
	lease, err := databaseServer.AcquireDatabase("default")
	require.NoError(t, err)
	defer lease.Release()
	_, err = lease.Database.Runtime().Auth().CreateUser(
		context.Background(), "default-admin", "default-admin-password", auth.RoleAdmin,
	)
	require.NoError(t, err)

	err = ensureServerAuthReady(context.Background(), databaseServer)
	require.ErrorContains(t, err, "database lab")
}
