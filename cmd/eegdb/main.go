package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/api"
	"github.com/eegdb/eegdb/pkg/api/tcp"
	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/config"
	"github.com/eegdb/eegdb/pkg/db"

	_ "github.com/eegdb/eegdb/docs"
)

// @title           EEGDB API
// @version         1.0
// @description     EEG Database HTTP REST API - Specialized time-series database for EEG data
// @termsOfService  http://swagger.io/terms/

// @contact.name   EEGDB Team
// @contact.url    https://github.com/eegdb/eegdb
// @contact.email  support@eegdb.dev

// @license.name  MIT
// @license.url   https://opensource.org/licenses/MIT

// @host      localhost:8080
// @BasePath  /

// @schemes http

func main() {
	var (
		configPath = flag.String("config", "", "YAML config file path")
		dataDir    = flag.String("data", "", "Data directory (overrides config)")
		importEDF  = flag.String("import-edf", "", "Import EDF file path")
		studyID    = flag.String("study", "", "Study ID")
		query      = flag.Bool("query", false, "Query mode")
		channel    = flag.String("channel", "", "Channel to query")
		verbose    = flag.Bool("v", false, "Verbose logging")
		server     = flag.Bool("server", false, "Run HTTP API server")
		port       = flag.Int("port", 0, "HTTP server port (0 = use config)")
		flushInt   = flag.Duration("flush-interval", -1, "Memtable flush interval (overrides config; 0 disables)")
		serverTCP  = flag.Bool("server-tcp", false, "Run TCP binary protocol server")
		tcpPort    = flag.Int("tcp-port", 0, "TCP server port (0 = use config)")
		authCreate = flag.String("auth-token-create", "", "Create API token (name) and print secret once")
		authRole   = flag.String("auth-token-role", "write", "Token role: read|write|admin")
		authList   = flag.Bool("auth-token-list", false, "List API tokens")
		authRevoke = flag.Int64("auth-token-revoke", 0, "Revoke API token by id")
	)
	flag.Parse()

	cfg, err := loadConfig(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}

	o := config.Overrides{DataDir: *dataDir, FlushInterval: *flushInt}
	if *port != 0 {
		o.HTTPPort = *port
	}
	if *tcpPort != 0 {
		o.TCPPort = *tcpPort
	}
	if err := cfg.ApplyOverrides(o); err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}

	cfg.ApplyLogging()
	cfg.SetVerbose(*verbose)

	if err := cfg.InitCluster(); err != nil {
		fmt.Fprintf(os.Stderr, "cluster: %v\n", err)
		os.Exit(1)
	}

	log := common.L("main")
	log.Info("EEGDB starting")

	if *authCreate != "" || *authList || *authRevoke > 0 {
		if err := runAuthCLI(cfg, *authCreate, *authRole, *authList, *authRevoke); err != nil {
			log.Error("auth command failed", "err", err)
			os.Exit(1)
		}
		return
	}

	if *server && *serverTCP {
		if err := runCombinedServer(cfg); err != nil {
			log.Error("combined server failed", "err", err)
			os.Exit(1)
		}
		return
	}

	if *server {
		if err := runServer(cfg); err != nil {
			log.Error("server failed", "err", err)
			os.Exit(1)
		}
		return
	}

	if *serverTCP {
		if err := runTCPServer(cfg); err != nil {
			log.Error("tcp server failed", "err", err)
			os.Exit(1)
		}
		return
	}

	dbOpts, err := cfg.DBOptions()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}
	// One-shot CLI modes: no background flush/GC/compaction.
	dbOpts.FlushInterval = 0
	dbOpts.GCInterval = 0
	dbOpts.CompactionInterval = 0

	if *importEDF != "" {
		if *studyID != "" {
			log.Warn("ignoring -study for import; study ID is assigned by the server")
		}
		if err := runImport(dbOpts, *importEDF); err != nil {
			log.Error("import failed", "err", err)
			os.Exit(1)
		}
		log.Info("import completed successfully")
		return
	}

	if *query {
		if *studyID == "" {
			log.Error("study ID is required for query")
			os.Exit(1)
		}
		if err := runQuery(dbOpts, *studyID, *channel); err != nil {
			log.Error("query failed", "err", err)
			os.Exit(1)
		}
		log.Info("query completed successfully")
		return
	}

	fmt.Println("EEGDB - EEG Database")
	fmt.Println("Usage:")
	fmt.Println("  Server: eegdb -config eegdb.yaml -server")
	fmt.Println("  Server: eegdb -server [-port 8080] [-data ./data]")
	fmt.Println("  Import: eegdb -import-edf file.edf   (study ID assigned by server)")
	fmt.Println("  Query:  eegdb -query -study study_001 -channel EEG_F3")
	fmt.Println("  Verbose: eegdb -v -import-edf file.edf")
}

func loadConfig(path string) (config.Config, error) {
	if path == "" {
		return config.Default(), nil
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

func runCombinedServer(cfg config.Config) error {
	log := common.L("main")

	dbOpts, err := cfg.DBOptions()
	if err != nil {
		return err
	}
	dbInstance, err := db.Open(dbOpts)
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	defer dbInstance.Close()
	if err := ensureAuthReady(dbInstance); err != nil {
		return err
	}

	tcpPort := cfg.Server.TCPPort
	tcpSrv := tcp.NewServer(dbInstance, tcpPort)
	go func() {
		log.Info("starting TCP server", "port", tcpPort)
		fmt.Printf("EEGDB TCP server running on port %d\n", tcpPort)
		if err := tcpSrv.Start(tcpPort); err != nil {
			log.Error("tcp server failed", "err", err)
		}
	}()

	httpCfg, err := cfg.HTTPServerSettings(cfg.Server.HTTPPort)
	if err != nil {
		return err
	}
	srv := api.NewServer(dbInstance, api.HTTPServerConfig{
		Port:         httpCfg.Port,
		ReadTimeout:  httpCfg.ReadTimeout,
		WriteTimeout: httpCfg.WriteTimeout,
	})

	log.Info("starting HTTP API server", "addr", fmt.Sprintf("http://localhost:%d", httpCfg.Port))
	fmt.Printf("EEGDB HTTP API server running on http://localhost:%d\n", httpCfg.Port)
	fmt.Println("Press Ctrl+C to stop")

	if err := srv.Start(); err != nil {
		return fmt.Errorf("server: %w", err)
	}
	return nil
}

func runServer(cfg config.Config) error {
	log := common.L("main")

	dbOpts, err := cfg.DBOptions()
	if err != nil {
		return err
	}
	dbInstance, err := db.Open(dbOpts)
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	defer dbInstance.Close()
	if err := ensureAuthReady(dbInstance); err != nil {
		return err
	}

	httpCfg, err := cfg.HTTPServerSettings(cfg.Server.HTTPPort)
	if err != nil {
		return err
	}
	srv := api.NewServer(dbInstance, api.HTTPServerConfig{
		Port:         httpCfg.Port,
		ReadTimeout:  httpCfg.ReadTimeout,
		WriteTimeout: httpCfg.WriteTimeout,
	})

	log.Info("starting HTTP API server", "addr", fmt.Sprintf("http://localhost:%d", httpCfg.Port))
	fmt.Printf("EEGDB HTTP API server running on http://localhost:%d\n", httpCfg.Port)
	fmt.Println("Endpoints:")
	fmt.Println("  GET    /health")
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
	fmt.Println()
	fmt.Println("Press Ctrl+C to stop")

	if err := srv.Start(); err != nil {
		return fmt.Errorf("server: %w", err)
	}
	return nil
}

func runTCPServer(cfg config.Config) error {
	log := common.L("main")

	dbOpts, err := cfg.DBOptions()
	if err != nil {
		return err
	}
	dbInstance, err := db.Open(dbOpts)
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	defer dbInstance.Close()
	if err := ensureAuthReady(dbInstance); err != nil {
		return err
	}

	port := cfg.Server.TCPPort
	srv := tcp.NewServer(dbInstance, port)

	log.Info("starting TCP server", "port", port)
	fmt.Printf("EEGDB TCP server running on port %d\n", port)
	fmt.Println("Protocol: EEGDB binary TCP protocol")
	fmt.Println("Frame: [Magic:EE][Length:4][MsgType:1][Payload:N][CRC32:4]")
	fmt.Println()
	fmt.Println("Press Ctrl+C to stop")

	if err := srv.Start(port); err != nil {
		return fmt.Errorf("tcp server: %w", err)
	}
	return nil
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
		return fmt.Errorf("auth enabled but no API tokens; create one: eegdb -auth-token-create bootstrap -auth-token-role admin")
	}
	return nil
}

func runAuthCLI(cfg config.Config, createName, role string, list bool, revokeID int64) error {
	dbOpts, err := cfg.DBOptions()
	if err != nil {
		return err
	}
	dbOpts.FlushInterval = 0
	dbOpts.GCInterval = 0
	dbOpts.CompactionInterval = 0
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
