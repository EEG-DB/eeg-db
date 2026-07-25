package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/eegdb/eegdb/pkg/api/httpapi"
	"github.com/eegdb/eegdb/pkg/api/tcpapi"
	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/common"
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

	cfg.ApplyLogging()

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

	if err := cfg.InitCluster(); err != nil {
		fmt.Fprintf(os.Stderr, "cluster: %v\n", err)
		exit(1)
	}

	log := common.L("main")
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

	dbOpts, err := cfg.DBOptions()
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

func runImport(dbOpts db.Options, edfPath string) error {
	log := common.L("main")
	log.Info("importing EDF", "file_path", edfPath)

	d, err := db.Open(dbOpts)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer d.Close()

	study, err := d.ImportEDF(edfPath, common.StudyAttrs{
		Lab:        "default",
		DeviceType: "EDF",
	})
	if err != nil {
		log.Error("import EDF failed", "file_path", edfPath, "err", err)
		return fmt.Errorf("import failed: %w", err)
	}

	fmt.Printf("Import complete:\n")
	fmt.Printf("  Study ID: %s\n", study.StudyID)
	if len(study.SSTableFiles) > 0 {
		fmt.Printf("  SSTable: %s\n", study.SSTableFiles[0].FilePath)
	}
	fmt.Printf("  Channels: %d\n", len(study.Channels))
	fmt.Printf("  Samples: %d\n", study.NumSamples)
	fmt.Printf("  Index range: [%d, %d)\n", study.StartIndex, study.EndIndex)

	return nil
}

func runQuery(dbOpts db.Options, studyID, channelName string) error {
	log := common.L("main")
	log.Info("querying study", "study_id", studyID, "channel", channelName)

	d, err := db.Open(dbOpts)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer d.Close()

	study, err := d.GetStudy(studyID)
	if err != nil {
		log.Error("get study failed", "study_id", studyID, "err", err)
		return fmt.Errorf("get study: %w", err)
	}

	if len(study.SSTableFiles) == 0 {
		log.Error("no sstables for study", "study_id", studyID)
		return fmt.Errorf("no sstables for study %s", studyID)
	}

	var targetChID uint16 = 0xFFFF
	for _, ch := range study.Channels {
		if ch.Label == channelName {
			targetChID = ch.ChannelID
			break
		}
	}
	if targetChID == 0xFFFF {
		log.Error("channel not found", "channel", channelName, "study_id", studyID)
		return fmt.Errorf("channel %s not found", channelName)
	}

	samples, err := d.QueryChannel(studyID, targetChID)
	if err != nil {
		log.Error("read channel failed", "channel_id", targetChID, "err", err)
		return fmt.Errorf("read channel: %w", err)
	}

	fmt.Printf("Study: %s\n", studyID)
	fmt.Printf("Channel: %s (ID: %d)\n", channelName, targetChID)
	fmt.Printf("Total samples: %d\n", len(samples))
	if len(samples) > 0 {
		fmt.Printf("First 10 samples: %v\n", samples[:min(10, len(samples))])
		fmt.Printf("Last 10 samples: %v\n", samples[max(0, len(samples)-10):])
	}

	return nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func runCheck(dbOpts db.Options) (bool, error) {
	d, err := db.Open(dbOpts)
	if err != nil {
		return false, fmt.Errorf("open database: %w", err)
	}
	defer d.Close()

	result, err := d.Check()
	if err != nil {
		return false, err
	}

	fmt.Println("EEGDB integrity check")
	fmt.Printf("  OK: %v\n", result.OK)
	fmt.Printf("  Studies: %d\n", result.Studies)
	fmt.Printf("  Referenced SSTables: %d\n", result.ReferencedSSTables)
	fmt.Printf("  Checked SSTables: %d\n", result.CheckedSSTables)
	fmt.Printf("  Missing SSTables: %d\n", result.MissingSSTables)
	fmt.Printf("  Corrupt SSTables: %d\n", result.CorruptSSTables)
	fmt.Printf("  Remote-only SSTables: %d\n", result.RemoteOnlySSTables)
	fmt.Printf("  Orphan SSTables: %d\n", result.OrphanSSTables)
	if len(result.Issues) > 0 {
		fmt.Println("  Issues:")
		for _, issue := range result.Issues {
			if issue.StudyID != "" {
				fmt.Printf("    [%s] study=%s path=%s %s\n", issue.Severity, issue.StudyID, issue.FilePath, issue.Message)
			} else {
				fmt.Printf("    [%s] path=%s %s\n", issue.Severity, issue.FilePath, issue.Message)
			}
		}
	}
	return result.OK, nil
}

func runBackup(dbOpts db.Options, destDir string) (*db.BackupManifest, error) {
	d, err := db.Open(dbOpts)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	defer d.Close()
	return d.Backup(destDir)
}

type serverProcess struct {
	name  string
	start func() error
	stop  func() error
}

type serverResult struct {
	name string
	err  error
}

func runServers(cfg config.Config, logFiles *logging.Manager) error {
	log := common.L("main")

	if !cfg.Server.HTTPEnabled && !cfg.Server.TCPEnabled {
		return fmt.Errorf("no server protocol enabled")
	}

	dbOpts, err := cfg.DBOptions()
	if err != nil {
		return err
	}
	dbOpts.AuditLogger = logFiles.AuditLogger()
	dbInstance, err := db.Open(dbOpts)
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	defer dbInstance.Close()
	if err := ensureAuthReady(dbInstance); err != nil {
		return err
	}

	allowed, err := cfg.AllowedIPList()
	if err != nil {
		return err
	}

	processes := make([]serverProcess, 0, 2)

	if cfg.Server.HTTPEnabled {
		httpCfg, err := cfg.HTTPServerSettings()
		if err != nil {
			return err
		}
		httpSrv := httpapi.NewHTTPServer(dbInstance, httpapi.HTTPServerConfig{
			Port:                  httpCfg.Port,
			ReadTimeout:           httpCfg.ReadTimeout,
			WriteTimeout:          httpCfg.WriteTimeout,
			AllowedIPs:            allowed,
			MaxQuerySamples:       httpCfg.MaxQuerySamples,
			MaxQueryConcurrent:    httpCfg.MaxQueryConcurrent,
			QueryTimeout:          httpCfg.QueryTimeout,
			AccessLogEnabled:      httpCfg.AccessLogEnabled,
			AccessLogIncludeQuery: httpCfg.AccessLogIncludeQuery,
			MetricsDisabled:       !httpCfg.MetricsEnabled,
			PprofEnabled:          httpCfg.PprofEnabled,
		}, logFiles.AccessLogger("http.access"))
		processes = append(processes, serverProcess{
			name:  "HTTP",
			start: httpSrv.Start,
			stop:  httpSrv.Stop,
		})

		log.Info("starting HTTP API server", "addr", fmt.Sprintf("http://localhost:%d", httpCfg.Port))
		fmt.Printf("EEGDB HTTP API server running on http://localhost:%d\n", httpCfg.Port)
		fmt.Println("Endpoints:")
		fmt.Println("  GET    /health")
		fmt.Println("  GET    /metrics")
		fmt.Println("  GET    /api/v1/stats")
		fmt.Println("  GET    /api/v1/studies")
		fmt.Println("  POST   /api/v1/studies")
		fmt.Println("  GET    /api/v1/studies/search?lab=...")
		fmt.Println("  GET    /api/v1/studies/{id}")
		fmt.Println("  PUT    /api/v1/studies/{id}")
		fmt.Println("  DELETE /api/v1/studies/{id}")
		fmt.Println("  POST   /api/v1/import/edf              (EDF import, auto study ID)")
		fmt.Println("  POST   /api/v1/studies/{id}/export")
		fmt.Println("  GET    /api/v1/studies/{id}/channels/{ch}/data")
		fmt.Println("  POST   /api/v1/studies/{id}/channels/{ch}/data")
		fmt.Println("  POST   /api/v1/studies/{id}/flush")
		fmt.Println("  GET/PUT /api/v1/admin/logging  (runtime debug/perf settings)")
		fmt.Println("  GET    /api/v1/admin/check     (read-only integrity check)")
		fmt.Println()
	}

	if cfg.Server.TCPEnabled {
		port := cfg.Server.TCPPort
		tcpSrv := tcpapi.NewTCPServer(dbInstance, tcpapi.TCPServerConfig{
			AllowedIPs:       allowed,
			AccessLogEnabled: cfg.Logging.AccessLog.Enabled,
		}, logFiles.AccessLogger("tcp.access"))
		processes = append(processes, serverProcess{
			name: "TCP",
			start: func() error {
				return tcpSrv.Start(port)
			},
			stop: tcpSrv.Stop,
		})

		log.Info("starting TCP server", "port", port)
		fmt.Printf("EEGDB TCP server running on port %d\n", port)
		fmt.Println("Protocol: EEGDB binary TCP protocol")
		fmt.Println("Frame: [Magic:EE][Length:4][MsgType:1][Payload:N][CRC32:4]")
		fmt.Println()
	}

	fmt.Println("Press Ctrl+C to stop")

	results := make(chan serverResult, len(processes))
	for _, process := range processes {
		process := process
		go func() {
			results <- serverResult{name: process.name, err: process.start()}
		}()
	}

	first := <-results
	for _, process := range processes {
		if process.name == first.name {
			continue
		}
		if err := process.stop(); err != nil {
			log.Warn("failed to stop server", "server", process.name, "err", err)
		}
		<-results
	}

	if first.err == nil {
		return fmt.Errorf("%s server stopped unexpectedly", first.name)
	}
	return fmt.Errorf("%s server: %w", first.name, first.err)
}

func ensureAuthReady(d *db.DB) error {
	svc := d.Auth()
	if svc == nil || !svc.Enabled() {
		return nil
	}
	n, err := svc.ActiveCount()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("auth enabled but no API tokens; create one: eegdb token create bootstrap --role admin --config <file>")
	}
	return nil
}

func runAuthCLI(cfg config.Config, logFiles *logging.Manager, createName, role string, list bool, revokeID int64) error {
	dbOpts, err := cfg.DBOptions()
	if err != nil {
		return err
	}
	dbOpts.FlushInterval = 0
	dbOpts.GCInterval = 0
	dbOpts.CompactionInterval = 0
	dbOpts.AuditLogger = logFiles.AuditLogger()
	d, err := db.Open(dbOpts)
	if err != nil {
		return err
	}
	defer d.Close()
	svc := d.Auth()
	if createName != "" {
		plain, rec, err := svc.CreateToken(createName, auth.Role(role))
		if err != nil {
			return err
		}
		fmt.Printf("Token created (save this secret; it cannot be retrieved again):\n")
		fmt.Printf("  id:    %d\n", rec.ID)
		fmt.Printf("  name:  %s\n", rec.Name)
		fmt.Printf("  role:  %s\n", rec.Role)
		fmt.Printf("  token: %s\n", plain)
		return nil
	}
	if list {
		tokens, err := svc.ListTokens()
		if err != nil {
			return err
		}
		for _, t := range tokens {
			rev := ""
			if t.RevokedAt != nil {
				rev = " revoked"
			}
			fmt.Printf("%d\t%s\t%s%s\t%s\n", t.ID, t.Name, t.Role, rev, t.CreatedAt.Format("2006-01-02"))
		}
		return nil
	}
	if revokeID > 0 {
		return svc.RevokeByID(revokeID)
	}
	return fmt.Errorf("no auth command specified")
}
