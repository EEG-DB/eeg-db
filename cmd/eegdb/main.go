package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/eegdb/eegdb/pkg/api"
	"github.com/eegdb/eegdb/pkg/api/tcp"
	"github.com/eegdb/eegdb/pkg/common"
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
	common.InitFromEnv()
	log := common.L("main")

	var (
		dataDir   = flag.String("data", "./data", "Data directory")
		importEDF = flag.String("import-edf", "", "Import EDF file path")
		studyID   = flag.String("study", "", "Study ID")
		query     = flag.Bool("query", false, "Query mode")
		channel   = flag.String("channel", "", "Channel to query")
		verbose   = flag.Bool("v", false, "Verbose logging")
		server    = flag.Bool("server", false, "Run HTTP API server")
		port      = flag.Int("port", 8080, "HTTP server port")
		flushInt  = flag.Duration("flush-interval", 5*time.Minute, "Automatic memtable flush interval")
		serverTCP = flag.Bool("server-tcp", false, "Run TCP binary protocol server")
		tcpPort   = flag.Int("tcp-port", 9090, "TCP server port")
	)
	flag.Parse()

	if *verbose {
		s := common.GetLogSettings()
		s.Level = slog.LevelDebug
		common.ApplyLogSettings(s)
	}

	log.Info("EEGDB starting")

	if *server {
		if err := runServer(*dataDir, *port, *flushInt); err != nil {
			log.Error("server failed", "err", err)
			os.Exit(1)
		}
		return
	}

	if *serverTCP {
		if err := runTCPServer(*dataDir, *tcpPort, *flushInt); err != nil {
			log.Error("tcp server failed", "err", err)
			os.Exit(1)
		}
		return
	}

	if *importEDF != "" {
		if *studyID != "" {
			log.Warn("ignoring -study for import; study ID is assigned by the server")
		}
		if err := runImport(*dataDir, *importEDF); err != nil {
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
		if err := runQuery(*dataDir, *studyID, *channel); err != nil {
			log.Error("query failed", "err", err)
			os.Exit(1)
		}
		log.Info("query completed successfully")
		return
	}

	fmt.Println("EEGDB - EEG Database")
	fmt.Println("Usage:")
	fmt.Println("  Server: eegdb -server [-port 8080]")
	fmt.Println("  Import: eegdb -import-edf file.edf   (study ID assigned by server)")
	fmt.Println("  Query:  eegdb -query -study study_001 -channel EEG_F3")
	fmt.Println("  Verbose: eegdb -v -import-edf file.edf")
}

func runImport(dataDir, edfPath string) error {
	log := common.L("main")
	log.Info("importing EDF", "file_path", edfPath)

	d, err := db.Open(db.Options{DataDir: dataDir, FlushInterval: 0})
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

func runQuery(dataDir, studyID, channelName string) error {
	log := common.L("main")
	log.Info("querying study", "study_id", studyID, "channel", channelName)

	d, err := db.Open(db.Options{DataDir: dataDir, FlushInterval: 0})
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

func runServer(dataDir string, port int, flushInterval time.Duration) error {
	log := common.L("main")

	dbInstance, err := db.Open(db.Options{DataDir: dataDir, FlushInterval: flushInterval})
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	defer dbInstance.Close()

	srv := api.NewServer(dbInstance, port)

	log.Info("starting HTTP API server", "addr", fmt.Sprintf("http://localhost:%d", port))
	fmt.Printf("EEGDB HTTP API server running on http://localhost:%d\n", port)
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

func runTCPServer(dataDir string, port int, flushInterval time.Duration) error {
	log := common.L("main")

	dbInstance, err := db.Open(db.Options{DataDir: dataDir, FlushInterval: flushInterval})
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	defer dbInstance.Close()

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
