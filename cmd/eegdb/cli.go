package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"
)

type commandKind string

const (
	commandHelp     commandKind = "help"
	commandServe    commandKind = "serve"
	commandImport   commandKind = "import"
	commandQuery    commandKind = "query"
	commandCheck    commandKind = "check"
	commandBackup   commandKind = "backup"
	commandRestore  commandKind = "restore"
	commandToken    commandKind = "token"
	commandUser     commandKind = "user"
	commandDatabase commandKind = "database"
)

const defaultDatabase = "default"

type tokenAction string

const (
	tokenCreate tokenAction = "create"
	tokenList   tokenAction = "list"
	tokenRevoke tokenAction = "revoke"
)

type databaseAction string

const (
	databaseCreate databaseAction = "create"
	databaseList   databaseAction = "list"
	databaseDelete databaseAction = "delete"
)

type cliCommand struct {
	kind           commandKind
	configPath     string
	databaseName   string
	databaseSet    bool
	path           string
	studyID        string
	channel        string
	tokenAction    tokenAction
	tokenName      string
	tokenRole      string
	tokenID        int64
	password       string
	passwordStdin  bool
	databaseAction databaseAction
	databaseTarget string
}

func parseCLI(args []string, getenv func(string) string) (cliCommand, error) {
	configPath, args, err := extractConfigPath(args)
	if err != nil {
		return cliCommand{}, err
	}
	if configPath == "" {
		configPath = strings.TrimSpace(getenv("EEGDB_CONFIG"))
	}
	if configPath == "" {
		configPath = "eegdb.yaml"
	}
	databaseName, databaseSpecified, args, err := extractDatabaseName(args)
	if err != nil {
		return cliCommand{}, err
	}
	if databaseName == "" {
		databaseName = strings.TrimSpace(getenv("EEGDB_DATABASE"))
		databaseSpecified = databaseName != ""
	}
	if databaseName == "" {
		databaseName = defaultDatabase
	}

	cmd := cliCommand{kind: commandServe, configPath: configPath, databaseName: databaseName, databaseSet: databaseSpecified}
	if len(args) == 0 {
		if databaseSpecified {
			return cliCommand{}, fmt.Errorf("--database is not valid with serve")
		}
		return cmd, nil
	}
	if args[0] == "help" {
		cmd.kind = commandHelp
		return cmd, nil
	}
	for _, arg := range args {
		if isHelp(arg) {
			cmd.kind = commandHelp
			return cmd, nil
		}
	}

	switch args[0] {
	case "serve":
		if databaseSpecified {
			return cliCommand{}, fmt.Errorf("--database is not valid with serve")
		}
		if err := requireNoArgs("serve", args[1:]); err != nil {
			return cliCommand{}, err
		}
	case "import":
		cmd.kind = commandImport
		cmd.path, err = requireOneArg("import", "EDF file", args[1:])
	case "query":
		cmd.kind = commandQuery
		cmd.studyID, cmd.channel, err = parseQueryArgs(args[1:])
	case "check":
		cmd.kind = commandCheck
		err = requireNoArgs("check", args[1:])
	case "backup":
		cmd.kind = commandBackup
		cmd.path, err = requireOneArg("backup", "destination", args[1:])
	case "restore":
		cmd.kind = commandRestore
		cmd.path, err = requireOneArg("restore", "backup source", args[1:])
	case "token":
		cmd.kind = commandToken
		cmd.tokenAction, cmd.tokenName, cmd.tokenRole, cmd.tokenID, err = parseTokenArgs(args[1:])
	case "user":
		cmd.kind = commandUser
		cmd.tokenAction, cmd.tokenName, cmd.tokenRole, cmd.password, cmd.passwordStdin, err = parseUserArgs(args[1:])
	case "database":
		if databaseSpecified {
			return cliCommand{}, fmt.Errorf("--database is not valid with database management commands")
		}
		cmd.kind = commandDatabase
		cmd.databaseAction, cmd.databaseTarget, err = parseDatabaseArgs(args[1:])
	default:
		err = fmt.Errorf("unknown command %q", args[0])
	}
	if err != nil {
		return cliCommand{}, err
	}
	return cmd, nil
}

func parseUserArgs(args []string) (tokenAction, string, string, string, bool, error) {
	if len(args) < 1 {
		return "", "", "", "", false, fmt.Errorf("user: expected create, list, or disable")
	}
	if args[0] == "list" {
		return tokenList, "", "", "", false, requireNoArgs("user list", args[1:])
	}
	if args[0] == "disable" {
		if len(args) != 2 {
			return "", "", "", "", false, fmt.Errorf("user disable: user ID is required")
		}
		return tokenRevoke, args[1], "", "", false, nil
	}
	if args[0] != "create" || len(args) < 2 {
		return "", "", "", "", false, fmt.Errorf("user create: username is required")
	}
	name, role, password := args[1], "", ""
	for i := 2; i < len(args); i++ {
		switch args[i] {
		case "--role":
			if i+1 >= len(args) {
				return "", "", "", "", false, fmt.Errorf("user create: --role requires a value")
			}
			i++
			role = args[i]
		case "--password":
			if i+1 >= len(args) {
				return "", "", "", "", false, fmt.Errorf("user create: --password requires a value")
			}
			i++
			password = args[i]
		case "--password-stdin":
			password = "-"
		default:
			return "", "", "", "", false, fmt.Errorf("user create: unknown option %q", args[i])
		}
	}
	if role == "" {
		return "", "", "", "", false, fmt.Errorf("user create: --role is required")
	}
	if password == "" {
		return "", "", "", "", false, fmt.Errorf("user create: --password-stdin is required")
	}
	return tokenCreate, name, role, password, password == "-", nil
}

func extractConfigPath(args []string) (string, []string, error) {
	var configPath string
	configSeen := false
	remaining := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-config" || arg == "--config":
			if configSeen {
				return "", nil, fmt.Errorf("config specified more than once")
			}
			if i+1 >= len(args) {
				return "", nil, fmt.Errorf("%s requires a path", arg)
			}
			i++
			configPath = args[i]
			configSeen = true
		case strings.HasPrefix(arg, "-config="):
			if configSeen {
				return "", nil, fmt.Errorf("config specified more than once")
			}
			configPath = strings.TrimPrefix(arg, "-config=")
			configSeen = true
		case strings.HasPrefix(arg, "--config="):
			if configSeen {
				return "", nil, fmt.Errorf("config specified more than once")
			}
			configPath = strings.TrimPrefix(arg, "--config=")
			configSeen = true
		default:
			remaining = append(remaining, arg)
		}
	}
	if configSeen && strings.TrimSpace(configPath) == "" {
		return "", nil, fmt.Errorf("config path cannot be empty")
	}
	return configPath, remaining, nil
}

func extractDatabaseName(args []string) (string, bool, []string, error) {
	var databaseName string
	databaseSeen := false
	remaining := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--database":
			if databaseSeen {
				return "", false, nil, fmt.Errorf("database specified more than once")
			}
			if i+1 >= len(args) {
				return "", false, nil, fmt.Errorf("--database requires a name")
			}
			i++
			databaseName = args[i]
			databaseSeen = true
		case strings.HasPrefix(arg, "--database="):
			if databaseSeen {
				return "", false, nil, fmt.Errorf("database specified more than once")
			}
			databaseName = strings.TrimPrefix(arg, "--database=")
			databaseSeen = true
		default:
			remaining = append(remaining, arg)
		}
	}
	if databaseSeen && strings.TrimSpace(databaseName) == "" {
		return "", false, nil, fmt.Errorf("database name cannot be empty")
	}
	return strings.TrimSpace(databaseName), databaseSeen, remaining, nil
}

func parseQueryArgs(args []string) (string, string, error) {
	var studyID, channel string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--study":
			if studyID != "" {
				return "", "", fmt.Errorf("query: --study specified more than once")
			}
			value, next, err := optionValue(args, i, "--study")
			if err != nil {
				return "", "", err
			}
			studyID, i = value, next
		case strings.HasPrefix(args[i], "--study="):
			if studyID != "" {
				return "", "", fmt.Errorf("query: --study specified more than once")
			}
			studyID = strings.TrimPrefix(args[i], "--study=")
		case args[i] == "--channel":
			if channel != "" {
				return "", "", fmt.Errorf("query: --channel specified more than once")
			}
			value, next, err := optionValue(args, i, "--channel")
			if err != nil {
				return "", "", err
			}
			channel, i = value, next
		case strings.HasPrefix(args[i], "--channel="):
			if channel != "" {
				return "", "", fmt.Errorf("query: --channel specified more than once")
			}
			channel = strings.TrimPrefix(args[i], "--channel=")
		default:
			return "", "", fmt.Errorf("query: unknown argument %q", args[i])
		}
	}
	if studyID == "" {
		return "", "", fmt.Errorf("query: --study is required")
	}
	if channel == "" {
		return "", "", fmt.Errorf("query: --channel is required")
	}
	return studyID, channel, nil
}

func parseTokenArgs(args []string) (tokenAction, string, string, int64, error) {
	if len(args) == 0 {
		return "", "", "", 0, fmt.Errorf("token: expected create, list, or revoke")
	}
	switch args[0] {
	case "create":
		name, role, err := parseTokenCreateArgs(args[1:])
		return tokenCreate, name, role, 0, err
	case "list":
		return tokenList, "", "", 0, requireNoArgs("token list", args[1:])
	case "revoke":
		rawID, err := requireOneArg("token revoke", "token ID", args[1:])
		if err != nil {
			return tokenRevoke, "", "", 0, err
		}
		id, err := strconv.ParseInt(rawID, 10, 64)
		if err != nil || id <= 0 {
			return tokenRevoke, "", "", 0, fmt.Errorf("token revoke: token ID must be a positive integer")
		}
		return tokenRevoke, "", "", id, nil
	default:
		return "", "", "", 0, fmt.Errorf("token: unknown action %q", args[0])
	}
}

func parseTokenCreateArgs(args []string) (string, string, error) {
	role := "admin"
	roleSeen := false
	var name string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--role":
			if roleSeen {
				return "", "", fmt.Errorf("token create: --role specified more than once")
			}
			value, next, err := optionValue(args, i, "--role")
			if err != nil {
				return "", "", err
			}
			role, i, roleSeen = value, next, true
		case strings.HasPrefix(args[i], "--role="):
			if roleSeen {
				return "", "", fmt.Errorf("token create: --role specified more than once")
			}
			role = strings.TrimPrefix(args[i], "--role=")
			roleSeen = true
		case strings.HasPrefix(args[i], "-"):
			return "", "", fmt.Errorf("token create: unknown option %q", args[i])
		case name == "":
			name = args[i]
		default:
			return "", "", fmt.Errorf("token create: unexpected argument %q", args[i])
		}
	}
	if name == "" {
		return "", "", fmt.Errorf("token create: token name is required")
	}
	switch role {
	case "read", "write", "admin":
	default:
		return "", "", fmt.Errorf("token create: role must be read, write, or admin")
	}
	return name, role, nil
}

func parseDatabaseArgs(args []string) (databaseAction, string, error) {
	if len(args) == 0 {
		return "", "", fmt.Errorf("database: expected create, list, or delete")
	}
	switch args[0] {
	case "create":
		name, err := requireOneArg("database create", "database name", args[1:])
		return databaseCreate, name, err
	case "list":
		return databaseList, "", requireNoArgs("database list", args[1:])
	case "delete":
		name, err := requireOneArg("database delete", "database name", args[1:])
		return databaseDelete, name, err
	default:
		return "", "", fmt.Errorf("database: unknown action %q", args[0])
	}
}

func optionValue(args []string, i int, option string) (string, int, error) {
	if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
		return "", i, fmt.Errorf("%s requires a value", option)
	}
	return args[i+1], i + 1, nil
}

func requireNoArgs(command string, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("%s: unexpected argument %q", command, args[0])
	}
	return nil
}

func requireOneArg(command, description string, args []string) (string, error) {
	if len(args) == 0 {
		return "", fmt.Errorf("%s: %s is required", command, description)
	}
	if len(args) > 1 {
		return "", fmt.Errorf("%s: unexpected argument %q", command, args[1])
	}
	return args[0], nil
}

func isHelp(arg string) bool {
	return arg == "-h" || arg == "--help"
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "EEGDB - EEG Database")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  eegdb [--config FILE] [serve]")
	fmt.Fprintln(w, "  eegdb [--config FILE] [--database NAME] import EDF_FILE")
	fmt.Fprintln(w, "  eegdb [--config FILE] [--database NAME] query --study ID --channel LABEL")
	fmt.Fprintln(w, "  eegdb [--config FILE] [--database NAME] check")
	fmt.Fprintln(w, "  eegdb [--config FILE] [--database NAME] backup DEST")
	fmt.Fprintln(w, "  eegdb [--config FILE] [--database NAME] restore SOURCE")
	fmt.Fprintln(w, "  eegdb [--config FILE] token create NAME [--role admin]                 # process token")
	fmt.Fprintln(w, "  eegdb [--config FILE] [--database NAME] token list")
	fmt.Fprintln(w, "  eegdb [--config FILE] [--database NAME] token revoke ID")
	fmt.Fprintln(w, "  eegdb [--config FILE] database create NAME")
	fmt.Fprintln(w, "  eegdb [--config FILE] database list")
	fmt.Fprintln(w, "  eegdb [--config FILE] database delete NAME")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Config path: --config/-config, then EEGDB_CONFIG, then ./eegdb.yaml")
	fmt.Fprintln(w, "Database: --database, then EEGDB_DATABASE, then default")
	fmt.Fprintln(w, "Token scope: process by default; use --database NAME for a database token")
}
