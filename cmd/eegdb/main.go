package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/EEG-DB/eeg-db/internal/bootstrap"
	"github.com/EEG-DB/eeg-db/pkg/audit"
	"github.com/EEG-DB/eeg-db/pkg/config"
	"github.com/EEG-DB/eeg-db/pkg/logging"
	"github.com/EEG-DB/eeg-db/pkg/server"
	db "github.com/EEG-DB/eegdb-storage/pkg/storage"

	_ "github.com/EEG-DB/eeg-db/docs"
)

// @title           EEGDB API
// @version         v1
// @description     EEG Database HTTP REST API - Specialized time-series database for EEG data
// @termsOfService  http://swagger.io/terms/

// @contact.name   EEGDB Team
// @contact.url    https://github.com/EEG-DB/eeg-db
// @contact.email  support@eegdb.dev

// @license.name  PolyForm Noncommercial 1.0.0 OR Commercial License
// @license.url   https://github.com/EEG-DB/eeg-db/blob/main/COMMERCIAL_LICENSE.md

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

	if cmd.kind == commandRestoreAll {
		if err := db.RestoreDeployment(ctx, cmd.path, cfg.Storage.DataDir); err != nil {
			fmt.Fprintln(os.Stderr, "restore-all:", err)
			os.Exit(1)
		}
		fmt.Println("Restored databases and catalog. Restore accounts and TLS separately.")
		return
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

	if cmd.userAction == userReset {
		if err := resetOffline(ctx, filepath.Join(cfg.Storage.DataDir, "accounts"), cmd, logFiles.AuditLogger()); err != nil {
			fmt.Fprintln(os.Stderr, "password reset:", err)
			exit(1)
			return
		}
		fmt.Println("Password reset successfully.")
		return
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
	case commandBackupAll:
		if err := withCommandServer(cfg, logFiles, func(s *server.Server) error { return s.Backup(ctx, cmd.path) }); err != nil {
			log.Error("backup-all failed", "err", err)
			exit(1)
		}
		fmt.Println("Backed up databases and catalog. Back up accounts and TLS separately.")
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
		password, err := readPasswordStdin(cmd.passwordStdin, cmd.password)
		if err != nil {
			log.Error("user command failed", "err", err)
			exit(1)
		}
		err = withCommandServer(cfg, logFiles, func(databaseServer *server.Server) error {
			svc, authErr := databaseServer.AccountAuth()
			if authErr != nil {
				return authErr
			}
			_, authErr = svc.BootstrapAdmin(ctx, cmd.username, password)
			return authErr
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
