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

	cmd, err = parseCLI([]string{"serve", "--config", "from-cli.yaml"}, getenv)
	require.NoError(t, err)
	assert.Equal(t, commandServe, cmd.kind)
	assert.Equal(t, "from-cli.yaml", cmd.configPath)

	cmd, err = parseCLI(nil, func(string) string { return "" })
	require.NoError(t, err)
	assert.Equal(t, "eegdb.yaml", cmd.configPath)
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
			name: "token create option after name",
			args: []string{"token", "create", "bootstrap", "--role", "admin"},
			want: cliCommand{kind: commandToken, tokenAction: tokenCreate, tokenName: "bootstrap", tokenRole: "admin"},
		},
		{
			name: "token list",
			args: []string{"token", "list"},
			want: cliCommand{kind: commandToken, tokenAction: tokenList},
		},
		{
			name: "token revoke",
			args: []string{"token", "revoke", "42"},
			want: cliCommand{kind: commandToken, tokenAction: tokenRevoke, tokenID: 42},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseCLI(tt.args, func(string) string { return "" })
			require.NoError(t, err)
			tt.want.configPath = "eegdb.yaml"
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestParseCLIRejectsInvalidAndLegacyArguments(t *testing.T) {
	tests := [][]string{
		{"-query", "-study", "study-1"},
		{"query", "--study", "study-1"},
		{"query", "--study", "one", "--study", "two", "--channel", "F3"},
		{"backup"},
		{"backup", "one", "two"},
		{"token"},
		{"token", "create", "name", "--role", "owner"},
		{"token", "revoke", "0"},
		{"--config="},
		{"--config", "one.yaml", "--config", "two.yaml"},
	}

	for _, args := range tests {
		_, err := parseCLI(args, func(string) string { return "" })
		assert.Error(t, err, "args: %v", args)
	}
}

func TestParseCLIHelpDoesNotRequireConfig(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"query", "--help"}, {"help", "token"}} {
		cmd, err := parseCLI(args, func(string) string { return "" })
		require.NoError(t, err)
		assert.Equal(t, commandHelp, cmd.kind)
	}
}
