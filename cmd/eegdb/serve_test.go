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
	require.NoError(t, databaseServer.CreateDatabase("lab"))
	processAuth, err := databaseServer.ProcessAuth()
	require.NoError(t, err)
	_, _, err = processAuth.CreateToken(context.Background(), "process-admin", auth.RoleAdmin)
	require.NoError(t, err)
	lease, err := databaseServer.AcquireDatabase("default")
	require.NoError(t, err)
	defer lease.Release()
	_, _, err = lease.Database.Runtime().Auth().CreateToken(
		context.Background(), "default-admin", auth.RoleAdmin,
	)
	require.NoError(t, err)

	err = ensureServerAuthReady(context.Background(), databaseServer)
	require.ErrorContains(t, err, "database lab")
}
