package main

import (
	"fmt"
	"io"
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
	commandUser     commandKind = "user"
	commandDatabase commandKind = "database"
)

const defaultDatabase = "default"

type userAction string

const (
	userCreate  userAction = "create"
	userList    userAction = "list"
	userDisable userAction = "disable"
	userGrant   userAction = "grant"
	userRevoke  userAction = "revoke"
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
	userAction     userAction
	username       string
	userRole       string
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
	databaseArgumentSpecified := databaseSpecified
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
	case "user":
		cmd.kind = commandUser
		cmd.userAction, cmd.username, cmd.userRole, cmd.password, cmd.passwordStdin, err = parseUserArgs(args[1:])
		if err == nil {
			switch cmd.userAction {
			case userGrant, userRevoke:
				if !databaseSpecified {
					return cliCommand{}, fmt.Errorf("user %s: --database is required", cmd.userAction)
				}
			default:
				if databaseArgumentSpecified {
					return cliCommand{}, fmt.Errorf("--database is only valid with user grant or user revoke")
				}
			}
		}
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

func parseUserArgs(args []string) (userAction, string, string, string, bool, error) {
	if len(args) < 1 {
		return "", "", "", "", false, fmt.Errorf("user: expected create, list, disable, grant, or revoke")
	}
	if args[0] == "list" {
		return userList, "", "", "", false, requireNoArgs("user list", args[1:])
	}
	if args[0] == "disable" {
		if len(args) != 2 {
			return "", "", "", "", false, fmt.Errorf("user disable: user ID is required")
		}
		return userDisable, args[1], "", "", false, nil
	}
	if args[0] == "revoke" {
		if len(args) != 2 {
			return "", "", "", "", false, fmt.Errorf("user revoke: user ID is required")
		}
		return userRevoke, args[1], "", "", false, nil
	}
	if args[0] == "grant" {
		if len(args) != 4 || args[2] != "--role" {
			return "", "", "", "", false, fmt.Errorf("user grant: expected USER_ID --role read|write")
		}
		if args[3] != "read" && args[3] != "write" {
			return "", "", "", "", false, fmt.Errorf("user grant: role must be read or write")
		}
		return userGrant, args[1], args[3], "", false, nil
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
		case "--password-stdin":
			password = "-"
		default:
			return "", "", "", "", false, fmt.Errorf("user create: unknown option %q", args[i])
		}
	}
	if role == "" {
		return "", "", "", "", false, fmt.Errorf("user create: --role is required")
	}
	if role != "user" && role != "admin" {
		return "", "", "", "", false, fmt.Errorf("user create: role must be user or admin")
	}
	if password == "" {
		return "", "", "", "", false, fmt.Errorf("user create: --password-stdin is required")
	}
	return userCreate, name, role, password, password == "-", nil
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
	fmt.Fprintln(w, "  eegdb [--config FILE] user create NAME --role ROLE --password-stdin")
	fmt.Fprintln(w, "  eegdb [--config FILE] user list")
	fmt.Fprintln(w, "  eegdb [--config FILE] user disable ID")
	fmt.Fprintln(w, "  eegdb [--config FILE] --database NAME user grant ID --role read|write")
	fmt.Fprintln(w, "  eegdb [--config FILE] --database NAME user revoke ID")
	fmt.Fprintln(w, "  eegdb [--config FILE] database create NAME")
	fmt.Fprintln(w, "  eegdb [--config FILE] database list")
	fmt.Fprintln(w, "  eegdb [--config FILE] database delete NAME")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Config path: --config/-config, then EEGDB_CONFIG, then ./eegdb.yaml")
	fmt.Fprintln(w, "Database: --database, then EEGDB_DATABASE, then default")
	fmt.Fprintln(w, "Accounts are global; read/write permissions are granted per database")
}
