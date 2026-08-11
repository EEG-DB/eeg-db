package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseCLIServeAndConfigPrecedence(t *testing.T) {
	getenv := func(key string) string {
		if key == "EEGDB_CONFIG" {
			return "from-env.yaml"
		}
		return ""
	}

	cmd, err := parseCLI(nil, getenv)
	require.NoError(t, err)
	assert.Equal(t, commandServe, cmd.kind)
	assert.Equal(t, "from-env.yaml", cmd.configPath)
	assert.Equal(t, defaultDatabase, cmd.databaseName)

	cmd, err = parseCLI([]string{"serve", "--config", "from-cli.yaml"}, getenv)
	require.NoError(t, err)
	assert.Equal(t, commandServe, cmd.kind)
	assert.Equal(t, "from-cli.yaml", cmd.configPath)

	cmd, err = parseCLI(nil, func(string) string { return "" })
	require.NoError(t, err)
	assert.Equal(t, "eegdb.yaml", cmd.configPath)

	cmd, err = parseCLI([]string{"query", "--study", "s1", "--channel", "F3"}, func(key string) string {
		if key == "EEGDB_DATABASE" {
			return "from-env"
		}
		return ""
	})
	require.NoError(t, err)
	assert.Equal(t, "from-env", cmd.databaseName)

	cmd, err = parseCLI([]string{"query", "--database", "from-cli", "--study", "s1", "--channel", "F3"}, func(key string) string {
		if key == "EEGDB_DATABASE" {
			return "from-env"
		}
		return ""
	})
	require.NoError(t, err)
	assert.Equal(t, "from-cli", cmd.databaseName)
}

func TestParseCLICommands(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want cliCommand
	}{
		{
			name: "import",
			args: []string{"import", "recording.edf"},
			want: cliCommand{kind: commandImport, path: "recording.edf"},
		},
		{
			name: "query",
			args: []string{"query", "--channel", "EEG F3", "--study=study-1"},
			want: cliCommand{kind: commandQuery, studyID: "study-1", channel: "EEG F3"},
		},
		{
			name: "check",
			args: []string{"check"},
			want: cliCommand{kind: commandCheck},
		},
		{
			name: "backup",
			args: []string{"backup", "backup-dir"},
			want: cliCommand{kind: commandBackup, path: "backup-dir"},
		},
		{
			name: "restore",
			args: []string{"restore", "backup-dir"},
			want: cliCommand{kind: commandRestore, path: "backup-dir"},
		},
		{
			name: "user create",
			args: []string{"user", "create", "bootstrap", "--role", "admin", "--password-stdin"},
			want: cliCommand{kind: commandUser, userAction: userCreate, username: "bootstrap", userRole: "admin", password: "-", passwordStdin: true},
		},
		{
			name: "ordinary user create",
			args: []string{"user", "create", "reader", "--role", "user", "--password-stdin"},
			want: cliCommand{kind: commandUser, userAction: userCreate, username: "reader", userRole: "user", password: "-", passwordStdin: true},
		},
		{name: "user list", args: []string{"user", "list"}, want: cliCommand{kind: commandUser, userAction: userList}},
		{name: "user disable", args: []string{"user", "disable", "42"}, want: cliCommand{kind: commandUser, userAction: userDisable, username: "42"}},
		{
			name: "database create",
			args: []string{"database", "create", "lab"},
			want: cliCommand{kind: commandDatabase, databaseAction: databaseCreate, databaseTarget: "lab"},
		},
		{
			name: "database list",
			args: []string{"database", "list"},
			want: cliCommand{kind: commandDatabase, databaseAction: databaseList},
		},
		{
			name: "database delete",
			args: []string{"database", "delete", "lab"},
			want: cliCommand{kind: commandDatabase, databaseAction: databaseDelete, databaseTarget: "lab"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseCLI(tt.args, func(string) string { return "" })
			require.NoError(t, err)
			tt.want.configPath = "eegdb.yaml"
			tt.want.databaseName = defaultDatabase
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestParseCLIUserDatabasePermissions(t *testing.T) {
	global, err := parseCLI([]string{"user", "list"}, func(string) string { return "" })
	require.NoError(t, err)
	assert.False(t, global.databaseSet)

	_, err = parseCLI([]string{"--database", "lab", "user", "list"}, func(string) string { return "" })
	require.ErrorContains(t, err, "only valid")

	grant, err := parseCLI([]string{"--database", "lab", "user", "grant", "42", "--role", "write"}, func(string) string { return "" })
	require.NoError(t, err)
	assert.Equal(t, userGrant, grant.userAction)
	assert.Equal(t, "42", grant.username)
	assert.Equal(t, "write", grant.userRole)
	assert.Equal(t, "lab", grant.databaseName)

	revoke, err := parseCLI([]string{"--database", "lab", "user", "revoke", "42"}, func(string) string { return "" })
	require.NoError(t, err)
	assert.Equal(t, userRevoke, revoke.userAction)
}

func TestParseCLIRejectsInvalidArguments(t *testing.T) {
	tests := [][]string{
		{"-query", "-study", "study-1"},
		{"query", "--study", "study-1"},
		{"query", "--study", "one", "--study", "two", "--channel", "F3"},
		{"backup"},
		{"backup", "one", "two"},
		{"token", "list"},
		{"user"},
		{"user", "create", "name", "--role", "admin", "--password", "secret"},
		{"user", "create", "name", "--role", "admin"},
		{"user", "create", "name", "--role", "owner", "--password-stdin"},
		{"user", "create", "name", "--role", "read", "--password-stdin"},
		{"user", "disable"},
		{"user", "grant", "1", "--role", "read"},
		{"--database", "lab", "user", "grant", "1", "--role", "admin"},
		{"user", "revoke", "1"},
		{"database"},
		{"database", "create"},
		{"database", "list", "extra"},
		{"database", "delete"},
		{"database", "unknown"},
		{"database", "list", "--database", "lab"},
		{"serve", "--database", "lab"},
		{"query", "--database=", "--study", "study-1", "--channel", "F3"},
		{"query", "--database", "one", "--database", "two", "--study", "study-1", "--channel", "F3"},
		{"--config="},
		{"--config", "one.yaml", "--config", "two.yaml"},
	}

	for _, args := range tests {
		_, err := parseCLI(args, func(string) string { return "" })
		assert.Error(t, err, "args: %v", args)
	}
}

func TestParseCLIHelpDoesNotRequireConfig(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"query", "--help"}, {"help", "user"}} {
		cmd, err := parseCLI(args, func(string) string { return "" })
		require.NoError(t, err)
		assert.Equal(t, commandHelp, cmd.kind)
	}
}
