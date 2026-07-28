package tcpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/internal/bootstrap"
	"github.com/eegdb/eegdb/pkg/ipallow"
	"github.com/eegdb/eegdb/pkg/logging"
	"github.com/eegdb/eegdb/pkg/server"
)

// TCPServerConfig configures the TCP server.
type TCPServerConfig struct {
	AllowedIPs       ipallow.List
	AccessLogEnabled bool
	ReadTimeout      time.Duration
	WriteTimeout     time.Duration
}

// TCPServer is a TCP server for high-throughput EEG data ingestion.
type TCPServer struct {
	databaseServer *server.Server
	allowed        ipallow.List
	listener       net.Listener
	listenerMu     sync.Mutex
	stopped        bool
	logger         *slog.Logger
	accessLogger   *slog.Logger
	stopCh         chan struct{}
	wg             sync.WaitGroup
	connections    map[net.Conn]struct{}
	connCount      int64
	connMu         sync.RWMutex
	writeCount     uint64
	writeMu        sync.RWMutex
	accessLog      bool
	readTimeout    time.Duration
	writeTimeout   time.Duration
	lifecycleCtx   context.Context
	lifecycleStop  context.CancelFunc
	invalidFrames  atomic.Uint64
	readTimeouts   atomic.Uint64
	writeTimeouts  atomic.Uint64
}

// NewTCPServer creates a new TCP server.
func NewTCPServer(databaseServer *server.Server, cfg TCPServerConfig, accessLogger *slog.Logger) *TCPServer {
	logger := logging.L("tcp")
	if accessLogger == nil {
		accessLogger = logging.L("tcp.access")
	}
	lifecycleCtx, lifecycleStop := context.WithCancel(context.Background())
	return &TCPServer{
		databaseServer: databaseServer,
		allowed:        cfg.AllowedIPs,
		logger:         logger,
		accessLogger:   accessLogger,
		accessLog:      cfg.AccessLogEnabled,
		readTimeout:    cfg.ReadTimeout,
		writeTimeout:   cfg.WriteTimeout,
		lifecycleCtx:   lifecycleCtx,
		lifecycleStop:  lifecycleStop,
		stopCh:         make(chan struct{}),
		connections:    make(map[net.Conn]struct{}),
	}
}

func (s *TCPServer) servicesForDatabase(databaseID string) (application.TCPServices, error) {
	if s.databaseServer == nil {
		return application.TCPServices{}, fmt.Errorf("database server is not configured")
	}
	database := s.databaseServer.DatabaseByName(databaseID)
	if database == nil {
		var err error
		database, err = s.databaseServer.OpenDatabase(databaseID)
		if err != nil {
			return application.TCPServices{}, err
		}
	}
	return bootstrap.TCPServices(database), nil
}

// Start starts the TCP server (blocking).
func (s *TCPServer) Start(port int) error {
	addr := fmt.Sprintf(":%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	return s.Serve(ln)
}

// Serve accepts TCP connections from an existing listener.
// It is useful for embedding and black-box integration tests.
func (s *TCPServer) Serve(ln net.Listener) error {
	s.listenerMu.Lock()
	if s.stopped {
		s.listenerMu.Unlock()
		ln.Close()
		return nil
	}
	s.listener = ln
	s.listenerMu.Unlock()

	s.logger.Info("TCP server listening", "addr", ln.Addr().String())

	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			select {
			case <-s.stopCh:
				return nil
			default:
				s.logger.Warn("accept error", "err", err)
				continue
			}
		}

		if !s.allowed.HostAllowed(conn.RemoteAddr().String()) {
			s.logger.Warn("connection rejected by IP allowlist", "remote", conn.RemoteAddr())
			conn.Close()
			continue
		}

		s.listenerMu.Lock()
		if s.stopped {
			s.listenerMu.Unlock()
			conn.Close()
			return nil
		}
		s.wg.Add(1)
		s.connMu.Lock()
		s.connections[conn] = struct{}{}
		s.connCount++
		s.connMu.Unlock()
		s.listenerMu.Unlock()

		go func(c net.Conn) {
			// Each session owns its cancellation scope while still inheriting
			// server shutdown cancellation.
			connectionCtx, cancelConnection := context.WithCancel(s.lifecycleCtx)
			defer cancelConnection()
			defer s.wg.Done()
			defer func() {
				s.connMu.Lock()
				delete(s.connections, c)
				s.connCount--
				s.connMu.Unlock()
				c.Close()
			}()

			s.handleProtobufConnection(connectionCtx, c)
		}(conn)
	}
}

// Stop gracefully shuts down the server.
func (s *TCPServer) Stop() error {
	s.listenerMu.Lock()
	if !s.stopped {
		s.stopped = true
		close(s.stopCh)
		s.lifecycleStop()
	}
	if s.listener != nil {
		s.listener.Close()
	}
	s.listenerMu.Unlock()

	s.connMu.Lock()
	for conn := range s.connections {
		conn.Close()
	}
	s.connMu.Unlock()

	s.wg.Wait()
	s.logger.Info("TCP server stopped")
	return nil
}

// Stats returns server statistics.
func (s *TCPServer) Stats() map[string]interface{} {
	s.connMu.RLock()
	conns := s.connCount
	s.connMu.RUnlock()

	s.writeMu.RLock()
	writes := s.writeCount
	s.writeMu.RUnlock()

	return map[string]interface{}{
		"active_connections": conns,
		"total_writes":       writes,
		"invalid_frames":     s.invalidFrames.Load(),
		"read_timeouts":      s.readTimeouts.Load(),
		"write_timeouts":     s.writeTimeouts.Load(),
	}
}
