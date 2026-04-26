package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/eegdb/eegdb/pkg/api"
	"github.com/eegdb/eegdb/pkg/api/tcp"
	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/ingest"
	"github.com/eegdb/eegdb/pkg/meta"
	"github.com/eegdb/eegdb/pkg/sstable"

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

var mainLogger = common.NewDefaultLogger("main")

func main() {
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
		common.DefaultLogger().SetLevel(common.LevelDebug)
	}

	mainLogger.Info("EEGDB starting")

	if *server {
		if err := runServer(*dataDir, *port, *flushInt); err != nil {
			mainLogger.Fatalf("server failed: %v", err)
		}
		return
	}

	if *serverTCP {
		if err := runTCPServer(*dataDir, *tcpPort, *flushInt); err != nil {
			mainLogger.Fatalf("tcp server failed: %v", err)
		}
		return
	}

	if *importEDF != "" {
		if *studyID == "" {
			mainLogger.Fatal("Study ID is required for import")
		}
		if err := runImport(*dataDir, *importEDF, *studyID); err != nil {
			mainLogger.Fatalf("import failed: %v", err)
		}
		mainLogger.Info("import completed successfully")
		return
	}

	if *query {
		if *studyID == "" {
			mainLogger.Fatal("Study ID is required for query")
		}
		if err := runQuery(*dataDir, *studyID, *channel); err != nil {
			mainLogger.Fatalf("query failed: %v", err)
		}
		mainLogger.Info("query completed successfully")
		return
	}

	fmt.Println("EEGDB - EEG Database")
	fmt.Println("Usage:")
	fmt.Println("  Server: eegdb -server [-port 8080]")
	fmt.Println("  Import: eegdb -import-edf file.edf -study study_001")
	fmt.Println("  Query:  eegdb -query -study study_001 -channel EEG_F3")
	fmt.Println("  Verbose: eegdb -v -import-edf file.edf -study study_001")
}

func runImport(dataDir, edfPath, studyID string) error {
	mainLogger.Infof("importing %s as study %s", edfPath, studyID)

	// Create directories
	sstableDir := filepath.Join(dataDir, "sstables")
	metaDir := filepath.Join(dataDir, "meta")
	for _, dir := range []string{sstableDir, metaDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			mainLogger.Errorf("create directory %s failed: %v", dir, err)
			return fmt.Errorf("create directory: %w", err)
		}
	}

	// Import EDF
	importer := ingest.NewEDFImporter(sstableDir)
	result, err := importer.Import(edfPath, studyID, common.StudyAttrs{
		Lab:  "default",
		DeviceType: "EDF",
	})
	if err != nil {
		mainLogger.Errorf("import EDF %s failed: %v", edfPath, err)
		return fmt.Errorf("import failed: %w", err)
	}

	// Save study metadata
	store, err := meta.NewStore(metaDir)
	if err != nil {
		mainLogger.Errorf("create meta store failed: %v", err)
		return fmt.Errorf("create store: %w", err)
	}

	study := &common.Study{
		StudyID:    studyID,
		Name:       studyID,
		Attributes: common.StudyAttrs{Lab: "default", DeviceType: "EDF"},
		Channels:   result.Channels,
		SSTableFiles: []common.SSTableRef{{
			FilePath:  result.SSTablePath,
			IndexRange: common.IndexRange{}, // TODO: set proper index range
			NumBlocks: result.NumBlocks,
		}},
	}

	if err := store.Create(study); err != nil {
		mainLogger.Errorf("save study %s failed: %v", studyID, err)
		return fmt.Errorf("save study: %w", err)
	}

	fmt.Printf("Import complete:\n")
	fmt.Printf("  SSTable: %s\n", result.SSTablePath)
	fmt.Printf("  Channels: %d\n", result.NumChannels)
	fmt.Printf("  Samples: %d\n", result.NumSamples)
	fmt.Printf("  Blocks: %d\n", result.NumBlocks)
	fmt.Printf("  Duration: %s\n", result.Duration)

	return nil
}

func runQuery(dataDir, studyID, channelName string) error {
	mainLogger.Infof("querying study %s channel %s", studyID, channelName)
	metaDir := filepath.Join(dataDir, "meta")

	store, err := meta.NewStore(metaDir)
	if err != nil {
		mainLogger.Errorf("create meta store failed: %v", err)
		return fmt.Errorf("create store: %w", err)
	}

	study, err := store.Get(studyID)
	if err != nil {
		mainLogger.Errorf("get study %s failed: %v", studyID, err)
		return fmt.Errorf("get study: %w", err)
	}

	if len(study.SSTableFiles) == 0 {
		mainLogger.Errorf("no sstables for study %s", studyID)
		return fmt.Errorf("no sstables for study %s", studyID)
	}

	// Find channel ID
	var targetChID uint16 = 0xFFFF
	for _, ch := range study.Channels {
		if ch.Label == channelName {
			targetChID = ch.ChannelID
			break
		}
	}
	if targetChID == 0xFFFF {
		mainLogger.Errorf("channel %s not found in study %s", channelName, studyID)
		return fmt.Errorf("channel %s not found", channelName)
	}

	// Read from SSTable
	reader, err := sstable.NewReader(study.SSTableFiles[0].FilePath)
	if err != nil {
		mainLogger.Errorf("open sstable %s failed: %v", study.SSTableFiles[0].FilePath, err)
		return fmt.Errorf("open sstable: %w", err)
	}
	defer reader.Close()

	samples, err := reader.ReadChannel(targetChID)
	if err != nil {
		mainLogger.Errorf("read channel %d failed: %v", targetChID, err)
		return fmt.Errorf("read channel: %w", err)
	}

	fmt.Printf("Study: %s\n", studyID)
	fmt.Printf("Channel: %s (ID: %d)\n", channelName, targetChID)
	fmt.Printf("Total samples: %d\n", len(samples))
	fmt.Printf("First 10 samples: %v\n", samples[:min(10, len(samples))])
	fmt.Printf("Last 10 samples: %v\n", samples[max(0, len(samples)-10):])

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
	dbInstance, err := db.Open(db.Options{DataDir: dataDir, FlushInterval: flushInterval})
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	defer dbInstance.Close()

	srv := api.NewServer(dbInstance, port)

	mainLogger.Infof("starting HTTP API server on http://localhost:%d", port)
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
	fmt.Println("  POST   /api/v1/studies/{id}/import")
	fmt.Println("  POST   /api/v1/studies/{id}/export")
	fmt.Println("  GET    /api/v1/studies/{id}/channels/{ch}/data")
	fmt.Println("  POST   /api/v1/studies/{id}/channels/{ch}/data")
	fmt.Println("  POST   /api/v1/studies/{id}/flush")
	fmt.Println()
	fmt.Println("Press Ctrl+C to stop")

	if err := srv.Start(); err != nil {
		return fmt.Errorf("server: %w", err)
	}
	return nil
}

func runTCPServer(dataDir string, port int, flushInterval time.Duration) error {
	dbInstance, err := db.Open(db.Options{DataDir: dataDir, FlushInterval: flushInterval})
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	defer dbInstance.Close()

	srv := tcp.NewServer(dbInstance, port)

	mainLogger.Infof("starting TCP server on port %d", port)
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
