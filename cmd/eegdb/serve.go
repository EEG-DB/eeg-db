package main

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb/internal/bootstrap"
	"github.com/eegdb/eegdb/internal/transport/httpapi"
	"github.com/eegdb/eegdb/internal/transport/tcpapi"
	"github.com/eegdb/eegdb/pkg/config"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/logging"
	"github.com/eegdb/eegdb/pkg/server"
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

func runServers(ctx context.Context, cfg config.Config, logFiles *logging.Manager) error {
	log := logging.L("main")

	if !cfg.Server.HTTPEnabled && !cfg.Server.TCPEnabled {
		return fmt.Errorf("no server protocol enabled")
	}

	dbOpts, err := bootstrap.DBOptions(cfg)
	if err != nil {
		return err
	}
	dbOpts.AuditLogger = logFiles.AuditLogger()
	serverInstance, err := server.Open(dbOpts)
	if err != nil {
		return fmt.Errorf("open server: %w", err)
	}
	defer serverInstance.Close()
	// Resolver 把传输层使用的 databaseID 转换成“数据库租约 + 窄服务集合”。
	// 请求/会话释放租约前，对应数据库不能被关闭或删除。
	serviceResolver := bootstrap.NewDatabaseServiceResolver(serverInstance)
	defer serviceResolver.Close()
	if err := ensureServerAuthReady(ctx, serverInstance); err != nil {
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
		httpSrv := httpapi.NewHTTPServer(serviceResolver, httpapi.HTTPServerConfig{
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
			TLSCertFile:           httpCfg.TLSCertFile,
			TLSKeyFile:            httpCfg.TLSKeyFile,
		}, logFiles.AccessLogger("http.access"))
		processes = append(processes, serverProcess{
			name:  "HTTP",
			start: httpSrv.Start,
			stop:  httpSrv.Stop,
		})

		scheme := "http"
		if httpCfg.TLSCertFile != "" {
			scheme = "https"
		}
		log.Info("starting HTTP API server", "addr", fmt.Sprintf("%s://localhost:%d", scheme, httpCfg.Port))
		fmt.Printf("EEGDB HTTP API server running on %s://localhost:%d\n", scheme, httpCfg.Port)
		fmt.Println("Endpoints:")
		fmt.Println("  GET    /health")
		fmt.Println("  GET    /metrics")
		fmt.Println("  Database API base: /api/v1/databases/{database}")
		fmt.Println("  GET    {base}/stats")
		fmt.Println("  GET    {base}/studies")
		fmt.Println("  POST   {base}/studies")
		fmt.Println("  GET    {base}/studies/search?lab=...")
		fmt.Println("  GET    {base}/studies/{id}")
		fmt.Println("  PUT    {base}/studies/{id}")
		fmt.Println("  DELETE {base}/studies/{id}")
		fmt.Println("  POST   {base}/import/edf              (EDF import, auto study ID)")
		fmt.Println("  POST   {base}/studies/{id}/export")
		fmt.Println("  GET    {base}/studies/{id}/channels/{ch}/data")
		fmt.Println("  POST   {base}/studies/{id}/channels/{ch}/data")
		fmt.Println("  POST   {base}/studies/{id}/flush")
		fmt.Println("  POST   /api/v1/process/auth/login")
		fmt.Println("  GET/PUT /api/v1/process/admin/logging  (runtime debug/perf settings)")
		fmt.Println("  GET    {base}/admin/check     (read-only integrity check)")
		fmt.Println()
	}

	if cfg.Server.TCPEnabled {
		tcpCfg, err := cfg.TCPServerSettings()
		if err != nil {
			return err
		}
		port := tcpCfg.Port
		tcpSrv := tcpapi.NewTCPServer(serviceResolver, tcpapi.TCPServerConfig{
			AllowedIPs:       allowed,
			AccessLogEnabled: cfg.Logging.AccessLog.Enabled,
			ReadTimeout:      tcpCfg.ReadTimeout,
			WriteTimeout:     tcpCfg.WriteTimeout,
			TLSCertFile:      tcpCfg.TLSCertFile,
			TLSKeyFile:       tcpCfg.TLSKeyFile,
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
	// 两种协议独立监听，但共享 catalog、数据库实例和进程级退出信号。
	for _, process := range processes {
		process := process
		go func() {
			results <- serverResult{name: process.name, err: process.start()}
		}()
	}

	select {
	case <-ctx.Done():
		// 收到 SIGINT/SIGTERM 时先停止接入，再等待所有监听协程退出。
		for _, process := range processes {
			if err := process.stop(); err != nil {
				log.Warn("failed to stop server", "server", process.name, "err", err)
			}
		}
		for range processes {
			<-results
		}
		return nil
	case first := <-results:
		// 任一监听器意外退出都停止另一个，避免只剩半套 API 继续对外服务。
		for _, process := range processes {
			if process.name == first.name {
				continue
			}
			if err := process.stop(); err != nil {
				log.Warn("failed to stop server", "server", process.name, "err", err)
			}
			<-results
		}

		if ctx.Err() != nil {
			return nil
		}
		if first.err == nil {
			return fmt.Errorf("%s server stopped unexpectedly", first.name)
		}
		return fmt.Errorf("%s server: %w", first.name, first.err)
	}
}

func ensureAuthReady(ctx context.Context, d *db.Database) error {
	svc := d.Runtime().Auth()
	if svc == nil || !svc.Enabled() {
		return nil
	}
	n, err := svc.ActiveAdminCount(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("auth enabled but no administrator account")
	}
	return nil
}

func ensureServerAuthReady(ctx context.Context, databaseServer *server.Server) error {
	processAuth, err := databaseServer.ProcessAuth()
	if err != nil {
		return err
	}
	if processAuth.Enabled() {
		admins, countErr := processAuth.ActiveAdminCount(ctx)
		if countErr != nil {
			return countErr
		}
		if admins == 0 {
			return fmt.Errorf("process: auth enabled but no administrator account; create one with user create")
		}
	}
	names, err := databaseServer.ListDatabases()
	if err != nil {
		return err
	}
	for _, name := range names {
		lease, err := databaseServer.AcquireDatabase(name)
		if err != nil {
			return err
		}
		authErr := ensureAuthReady(ctx, lease.Database)
		lease.Release()
		if authErr != nil {
			return fmt.Errorf("database %s: %w; create one with --database %s user create", name, authErr, name)
		}
	}
	return nil
}
