package main

import (
	"fmt"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/api/httpapi"
	"github.com/eegdb/eegdb/pkg/api/tcpapi"
	"github.com/eegdb/eegdb/pkg/config"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/logging"
)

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
	log := logging.L("main")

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
	httpServices := application.HTTPServices{
		StudyService:       dbInstance,
		SignalReadService:  dbInstance,
		SignalWriteService: dbInstance,
		EventService:       dbInstance,
		QualityService:     dbInstance,
		MaintenanceService: dbInstance,
		RuntimeService:     dbInstance,
	}
	tcpServices := application.TCPServices{
		TCPStudyService:       dbInstance,
		SignalReadService:     dbInstance,
		TCPSignalWriteService: dbInstance,
		TCPEventService:       dbInstance,
		TCPRuntimeService:     dbInstance,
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
		httpSrv := httpapi.NewHTTPServer(httpServices, httpapi.HTTPServerConfig{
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
		tcpCfg, err := cfg.TCPServerSettings()
		if err != nil {
			return err
		}
		port := tcpCfg.Port
		tcpSrv := tcpapi.NewTCPServer(tcpServices, tcpapi.TCPServerConfig{
			AllowedIPs:       allowed,
			AccessLogEnabled: cfg.Logging.AccessLog.Enabled,
			ReadTimeout:      tcpCfg.ReadTimeout,
			WriteTimeout:     tcpCfg.WriteTimeout,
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
		fmt.Println("Protocol: EEGDB Protobuf TCP protocol v1")
		fmt.Println(`Frame: [Magic:"EDB":3][Length:uint32-le][Envelope:protobuf][CRC32C:uint32-le]`)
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
