package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/eegdb/eegdb/internal/bootstrap"
	"github.com/eegdb/eegdb/pkg/config"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/logging"

	_ "github.com/eegdb/eegdb/docs"
)

// @title           EEGDB API
// @version         1.0
// @description     EEG Database HTTP REST API - Specialized time-series database for EEG data
// @termsOfService  http://swagger.io/terms/

// @contact.name   EEGDB Team
// @contact.url    https://github.com/eegdb/eegdb
// @contact.email  support@eegdb.dev

// @license.name  PolyForm Noncommercial License 1.0.0
// @license.url   https://polyformproject.org/licenses/noncommercial/1.0.0/

// @host      localhost:8080
// @BasePath  /

// @schemes http

func main() {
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

	if cmd.kind == commandToken {
		if err := runAuthCLI(cfg, logFiles, cmd.tokenName, cmd.tokenRole, cmd.tokenAction == tokenList, cmd.tokenID); err != nil {
			log.Error("auth command failed", "err", err)
			exit(1)
		}
		return
	}

	if cmd.kind == commandServe {
		if err := runServers(cfg, logFiles); err != nil {
			log.Error("server failed", "err", err)
			exit(1)
		}
		return
	}

	dbOpts, err := bootstrap.DBOptions(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		exit(1)
	}
	// One-shot CLI modes: no background flush/GC/compaction.
	dbOpts.FlushInterval = 0
	dbOpts.GCInterval = 0
	dbOpts.CompactionInterval = 0
	dbOpts.AuditLogger = logFiles.AuditLogger()

	switch cmd.kind {
	case commandRestore:
		manifest, err := db.RestoreBackup(cmd.path, dbOpts.DataDir)
		if err != nil {
			log.Error("restore failed", "err", err)
			exit(1)
		}
		fmt.Printf("Restore complete:\n")
		fmt.Printf("  Backup: %s\n", cmd.path)
		fmt.Printf("  Data dir: %s\n", dbOpts.DataDir)
		fmt.Printf("  Files: %d\n", len(manifest.Files))
	case commandImport:
		if err := runImport(dbOpts, cmd.path); err != nil {
			log.Error("import failed", "err", err)
			exit(1)
		}
		log.Info("import completed successfully")
	case commandQuery:
		if err := runQuery(dbOpts, cmd.studyID, cmd.channel); err != nil {
			log.Error("query failed", "err", err)
			exit(1)
		}
		log.Info("query completed successfully")
	case commandCheck:
		ok, err := runCheck(dbOpts)
		if err != nil {
			log.Error("check failed", "err", err)
			exit(1)
		}
		if !ok {
			exit(2)
		}
	case commandBackup:
		manifest, err := runBackup(dbOpts, cmd.path)
		if err != nil {
			log.Error("backup failed", "err", err)
			exit(1)
		}
		fmt.Printf("Backup complete:\n")
		fmt.Printf("  Destination: %s\n", cmd.path)
		fmt.Printf("  Files: %d\n", len(manifest.Files))
	}
}

func loadConfig(path string) (config.Config, error) {
	if path == "" {
		return config.Config{}, fmt.Errorf("config path is empty")
	}
	return config.Load(path)
}
