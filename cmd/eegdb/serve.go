package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"strings"

	"github.com/EEG-DB/eeg-db/internal/bootstrap"
	"github.com/EEG-DB/eeg-db/internal/platform"
	"github.com/EEG-DB/eeg-db/internal/transport/httpapi"
	"github.com/EEG-DB/eeg-db/internal/transport/tcpapi"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	"github.com/EEG-DB/eeg-db/pkg/config"
	"github.com/EEG-DB/eeg-db/pkg/logging"
	"github.com/EEG-DB/eeg-db/pkg/server"
	"golang.org/x/term"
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
	serverOpts, err := bootstrap.ServerOptions(cfg)
	if err != nil {
		return err
	}
	serverOpts.AuditLogger = logFiles.AuditLogger()
	serverInstance, err := server.OpenWithOptions(dbOpts, serverOpts)
	if err != nil {
		return fmt.Errorf("open server: %w", err)
	}
	defer serverInstance.Close()
	// Resolver 把传输层使用的 databaseID 转换成“数据库租约 + 窄服务集合”。
	// 请求/会话释放租约前，对应数据库不能被关闭或删除。
	serviceResolver := bootstrap.NewDatabaseServiceResolver(serverInstance)
	defer serviceResolver.Close()
	if err := ensureServerAuthReady(ctx, serverInstance, func(service *auth.AccountService) error {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return fmt.Errorf("initial administrator setup requires an interactive terminal; use: user create ADMIN_NAME --password-stdin")
		}
		return promptInitialAdmin(ctx, service, os.Stdin, os.Stdout, func() ([]byte, error) {
			return term.ReadPassword(int(os.Stdin.Fd()))
		})
	}); err != nil {
		return err
	}
	allowed, err := cfg.AllowedIPList()
	if err != nil {
		return err
	}

	if err := bootstrap.PrepareTLS(&cfg); err != nil {
		return fmt.Errorf("prepare TLS: %w", err)
	}
	proxies, err := cfg.Server.ProxyList()
	if err != nil {
		return err
	}
	if proxies.Enabled() {
		log.Info("TLS terminated by trusted proxy", "bind_address", cfg.Server.BindAddress)
	}

	processes := make([]serverProcess, 0, 2)

	catalog, err := platform.Open(cfg.Storage.DataDir)
	if err != nil {
		return fmt.Errorf("open platform metadata: %w", err)
	}
	defer catalog.Close()
	archive, err := platform.OpenArchive(catalog, cfg.Storage.DataDir)
	if err != nil {
		return fmt.Errorf("open dataset archive: %w", err)
	}
	defer archive.Close()
	if cfg.Server.HTTPEnabled {
		httpCfg, err := cfg.HTTPServerSettings()
		if err != nil {
			return err
		}
		httpSrv := httpapi.NewHTTPServer(serviceResolver, httpapi.HTTPServerConfig{
			Archive:               archive,
			PlatformDB:            catalog,
			Port:                  httpCfg.Port,
			ReadTimeout:           httpCfg.ReadTimeout,
			WriteTimeout:          httpCfg.WriteTimeout,
			AllowedIPs:            allowed,
			BindAddress:           cfg.Server.BindAddress,
			TrustedProxies:        proxies,
			MaxQuerySamples:       httpCfg.MaxQuerySamples,
			MaxReadSamples:        httpCfg.MaxReadSamples,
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
		host := cfg.Server.BindAddress
		if host == "" {
			host = "localhost"
		}
		addr := scheme + "://" + net.JoinHostPort(host, fmt.Sprint(httpCfg.Port))
		log.Info("starting HTTP API server", "addr", addr)
		fmt.Printf("EEGDB HTTP API server running on %s\n", addr)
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
		fmt.Println("  GET    {base}/studies/{id}/channels/{ch}/data")
		fmt.Println("  POST   {base}/studies/{id}/channels/{ch}/data")
		fmt.Println("  POST   {base}/studies/{id}/flush")
		fmt.Println("  POST   /api/v1/auth/login")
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
			PlatformDB: catalog, Archive: archive, MaxSamples: cfg.Query.MaxSamples, MaxReadSamples: cfg.Query.MaxReadSamples, MaxConcurrent: cfg.Query.MaxConcurrent,
			AllowedIPs:       allowed,
			BindAddress:      cfg.Server.BindAddress,
			TrustedProxies:   proxies,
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

func ensureServerAuthReady(ctx context.Context, databaseServer *server.Server, initialize func(*auth.AccountService) error) error {
	accountAuth, err := databaseServer.AccountAuth()
	if err != nil {
		return err
	}
	if !accountAuth.Enabled() {
		return nil
	}
	adminCount, err := accountAuth.ActiveAdminCount(ctx)
	if err != nil {
		return err
	}
	if adminCount == 0 {
		if initialize == nil {
			return fmt.Errorf("auth enabled but the initial admin account is missing")
		}
		return initialize(accountAuth)
	}
	return nil
}

func promptInitialAdmin(ctx context.Context, service *auth.AccountService, input io.Reader, output io.Writer, readPassword func() ([]byte, error)) error {
	fmt.Fprintln(output, "No administrator account exists. Create the initial global administrator.")
	reader := bufio.NewReader(input)
	for attempt := 1; attempt <= 3; attempt++ {
		fmt.Fprint(output, "Administrator username [admin]: ")
		username, err := reader.ReadString('\n')
		if err != nil && len(username) == 0 {
			return fmt.Errorf("read administrator username: %w", err)
		}
		username = strings.TrimSpace(username)
		if username == "" {
			username = "admin"
		}
		fmt.Fprintln(output, auth.PasswordRequirements)
		fmt.Fprint(output, "Administrator password: ")
		password, err := readPassword()
		fmt.Fprintln(output)
		if err != nil {
			return fmt.Errorf("read administrator password: %w", err)
		}
		if err := auth.ValidatePassword(string(password)); err != nil {
			fmt.Fprintf(output, "Administrator setup failed: %v\n", err)
			continue
		}
		fmt.Fprint(output, "Confirm administrator password: ")
		confirmation, err := readPassword()
		fmt.Fprintln(output)
		if err != nil {
			return fmt.Errorf("confirm administrator password: %w", err)
		}
		if string(password) != string(confirmation) {
			fmt.Fprintln(output, "Administrator passwords do not match; try again.")
			continue
		}
		admin, err := service.BootstrapAdmin(ctx, username, string(password))
		if err != nil {
			fmt.Fprintf(output, "Administrator setup failed: %v\n", err)
			continue
		}
		fmt.Fprintf(output, "Administrator %q created.\n", admin.Username)
		return nil
	}
	return fmt.Errorf("administrator setup failed after 3 attempts")
}
