package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/eegdb/eegdb/internal/bootstrap"
	"github.com/eegdb/eegdb/pkg/audit"
	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/config"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/logging"
	"github.com/eegdb/eegdb/pkg/server"

	_ "github.com/eegdb/eegdb/docs"
)

// @title           EEGDB API
// @version         v1
// @description     EEG Database HTTP REST API - Specialized time-series database for EEG data
// @termsOfService  http://swagger.io/terms/

// @contact.name   EEGDB Team
// @contact.url    https://github.com/eegdb/eegdb
// @contact.email  support@eegdb.dev

// @license.name  PolyForm Noncommercial License 1.0.0
// @license.url   https://polyformproject.org/licenses/noncommercial/1.0.0/

// @host      localhost:8080
// @BasePath  /

// @schemes https
// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization

func main() {
	// main 只负责进程级编排：解析命令、加载配置、初始化日志，再把具体
	// serve/import/query 等用例交给 bootstrap 组装出的服务。存储逻辑不应下沉到这里。
	cmd, err := parseCLI(os.Args[1:], os.Getenv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "command: %v\n\n", err)
		printUsage(os.Stderr)
		os.Exit(2)
	}
	if cmd.kind == commandHelp {
		printUsage(os.Stdout)
		return
	}
	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	cfg, err := loadConfig(cmd.configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}

	bootstrap.ApplyLogging(cfg)

	logFiles, err := logging.NewManager(logging.Config{
		Format:          cfg.Logging.Format,
		AccessEnabled:   cfg.Logging.AccessLog.Enabled,
		AccessPath:      cfg.Logging.AccessLog.Path,
		AuditEnabled:    cfg.Audit.Enabled,
		AuditPath:       filepath.Join(cfg.Storage.DataDir, "audit.log"),
		AuditMaxSizeMB:  cfg.Audit.MaxSizeMB,
		AuditMaxBackups: cfg.Audit.MaxBackups,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "logging: %v\n", err)
		os.Exit(1)
	}
	defer logFiles.Close()
	exit := func(code int) {
		_ = logFiles.Close()
		os.Exit(code)
	}

	if err := bootstrap.InitCluster(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "cluster: %v\n", err)
		exit(1)
	}

	log := logging.L("main")
	log.Info("EEGDB starting")

	if cmd.kind == commandServe {
		// 常驻模式同时托管 HTTP/TCP；其他分支都是打开单个数据库后执行一次即退出。
		if err := runServers(ctx, cfg, logFiles); err != nil {
			log.Error("server failed", "err", err)
			exit(1)
		}
		return
	}

	switch cmd.kind {
	case commandRestore:
		dbOpts, err := bootstrap.DBOptions(cfg)
		if err != nil {
			log.Error("restore config failed", "err", err)
			exit(1)
		}
		restoreDir, err := databaseRestoreDir(dbOpts.DataDir, cmd.databaseName)
		if err != nil {
			log.Error("restore database name invalid", "err", err)
			exit(1)
		}
		manifest, err := db.RestoreBackup(ctx, cmd.path, restoreDir)
		if err != nil {
			log.Error("restore failed", "err", err)
			exit(1)
		}
		fmt.Printf("Restore complete:\n")
		fmt.Printf("  Backup: %s\n", cmd.path)
		fmt.Printf("  Database: %s\n", cmd.databaseName)
		fmt.Printf("  Data dir: %s\n", restoreDir)
		fmt.Printf("  Files: %d\n", len(manifest.Files))
	case commandImport:
		err := withCommandDatabase(cfg, logFiles, cmd.databaseName, func(database *db.Database) error {
			study, importErr := runImport(ctx, bootstrap.CommandServices(database), cmd.path)
			if importErr == nil {
				database.Runtime().Audit(audit.Event{Action: audit.ActionImportEDF, StudyID: study.StudyID, Detail: map[string]interface{}{
					"file": cmd.path, "channels": len(study.Channels), "samples": study.NumSamples,
				}})
			}
			return importErr
		})
		if err != nil {
			log.Error("import failed", "err", err)
			exit(1)
		}
		log.Info("import completed successfully")
	case commandQuery:
		err := withCommandDatabase(cfg, logFiles, cmd.databaseName, func(database *db.Database) error {
			queryErr := runQuery(ctx, bootstrap.CommandServices(database), cmd.studyID, cmd.channel)
			if queryErr == nil {
				database.Runtime().Audit(audit.Event{Action: audit.ActionQueryChannel, StudyID: cmd.studyID, Detail: map[string]interface{}{
					"channel": cmd.channel,
				}})
			}
			return queryErr
		})
		if err != nil {
			log.Error("query failed", "err", err)
			exit(1)
		}
		log.Info("query completed successfully")
	case commandCheck:
		ok := false
		err := withCommandDatabase(cfg, logFiles, cmd.databaseName, func(database *db.Database) error {
			var checkErr error
			ok, checkErr = runCheck(ctx, database.Maintenance())
			return checkErr
		})
		if err != nil {
			log.Error("check failed", "err", err)
			exit(1)
		}
		if !ok {
			exit(2)
		}
	case commandBackup:
		var manifest *db.BackupManifest
		err := withCommandDatabase(cfg, logFiles, cmd.databaseName, func(database *db.Database) error {
			var backupErr error
			manifest, backupErr = runBackup(ctx, database.Maintenance(), cmd.path)
			return backupErr
		})
		if err != nil {
			log.Error("backup failed", "err", err)
			exit(1)
		}
		fmt.Printf("Backup complete:\n")
		fmt.Printf("  Destination: %s\n", cmd.path)
		fmt.Printf("  Files: %d\n", len(manifest.Files))
	case commandUser:
		run := func(svc *auth.AccountService) error {
			switch cmd.userAction {
			case userCreate:
				password, readErr := readPasswordStdin(cmd.passwordStdin, cmd.password)
				if readErr != nil {
					return readErr
				}
				_, err := svc.CreateUser(ctx, cmd.username, password, cmd.userRole == "admin")
				return err
			case userList:
				users, err := svc.ListUsers(ctx)
				if err != nil {
					return err
				}
				for _, user := range users {
					role := "user"
					if user.IsAdmin {
						role = "admin"
					}
					fmt.Printf("%d\t%s\t%s\t%t", user.ID, user.Username, role, user.DisabledAt != nil)
					for _, permission := range user.Permissions {
						fmt.Printf("\t%s:%s", permission.DatabaseID, permission.Permission)
					}
					fmt.Println()
				}
				return nil
			case userDisable:
				id, err := strconv.ParseInt(cmd.username, 10, 64)
				if err != nil {
					return fmt.Errorf("user disable: invalid user ID")
				}
				return svc.DisableUser(ctx, id)
			case userGrant, userRevoke:
				id, err := strconv.ParseInt(cmd.username, 10, 64)
				if err != nil {
					return fmt.Errorf("user %s: invalid user ID", cmd.userAction)
				}
				if cmd.userAction == userGrant {
					return svc.SetDatabasePermission(ctx, id, cmd.databaseName, auth.Role(cmd.userRole))
				}
				return svc.RevokeDatabasePermission(ctx, id, cmd.databaseName)
			}
			return fmt.Errorf("unknown user action")
		}
		err := withCommandServer(cfg, logFiles, func(databaseServer *server.Server) error {
			if cmd.userAction == userGrant || cmd.userAction == userRevoke {
				lease, acquireErr := databaseServer.AcquireDatabase(cmd.databaseName)
				if acquireErr != nil {
					return acquireErr
				}
				lease.Release()
			}
			svc, authErr := databaseServer.AccountAuth()
			if authErr != nil {
				return authErr
			}
			return run(svc)
		})
		if err != nil {
			log.Error("user command failed", "err", err)
			exit(1)
		}
	case commandDatabase:
		err := withCommandServer(cfg, logFiles, func(databaseServer *server.Server) error {
			return runDatabaseCLI(databaseServer, cmd.databaseAction, cmd.databaseTarget, os.Stdout)
		})
		if err != nil {
			log.Error("database command failed", "err", err)
			exit(1)
		}
	}
}

func readPasswordStdin(required bool, value string) (string, error) {
	if !required {
		return "", fmt.Errorf("user create: --password-stdin is required")
	}
	b, err := io.ReadAll(os.Stdin)
	if err != nil {
		return "", err
	}
	password := strings.TrimRight(string(b), "\r\n")
	if password == "" {
		return "", fmt.Errorf("password is empty")
	}
	return password, nil
}

func loadConfig(path string) (config.Config, error) {
	if path == "" {
		return config.Config{}, fmt.Errorf("config path is empty")
	}
	return config.Load(path)
}
