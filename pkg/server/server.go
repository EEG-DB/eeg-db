package server

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/EEG-DB/eeg-db/pkg/accountstore"
	"github.com/EEG-DB/eeg-db/pkg/audit"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	db "github.com/EEG-DB/eegdb-storage/pkg/storage"
)

const (
	defaultDatabaseName = "default"
	databasesDirName    = "databases"
)

var (
	ErrDatabaseExists      = errors.New("database already exists")
	ErrDatabaseNotFound    = errors.New("database not found")
	ErrDatabaseBusy        = errors.New("database is in use")
	ErrCannotDeleteDefault = errors.New("default database cannot be deleted")
	ErrInvalidDatabaseName = errors.New("invalid database name")
	ErrServerClosed        = errors.New("database server is closed")
)

type registryEntry struct {
	database *db.Database
	opening  chan struct{}
	leases   int
	closing  bool
}

// Lease pins one database handle until Release is called.
type Lease struct {
	Database *db.Database
	server   *Server
	name     string
	once     sync.Once
}

func (l *Lease) Release() {
	if l == nil {
		return
	}
	l.once.Do(func() {
		l.server.release(l.name)
	})
}

// Server separates the persistent database catalog from the runtime handle registry.
type Server struct {
	deploymentMu sync.RWMutex
	ownedCatalog *db.Catalog
	rootDir      string
	template     db.Options
	defaultName  string
	catalog      *catalog
	accountAuth  *auth.AccountService
	accountMeta  *accountstore.AccountStore

	mu        sync.Mutex
	cond      *sync.Cond
	registry  map[string]*registryEntry
	closed    bool
	closeOnce sync.Once
	closeDone chan struct{}
	closeErr  error

	lifecycleMu           sync.RWMutex
	lifecycleListeners    map[uint64]func(DatabaseLifecycleEvent)
	nextLifecycleListener uint64
}

// ServerOptions configures account authentication and its server-owned audit sink.
type ServerOptions struct {
	AuthEnabled        bool
	SessionIdleTimeout time.Duration
	AuthTokenTTL       time.Duration // Deprecated: use SessionIdleTimeout.
	AuditLogger        *audit.Logger
}

// Open opens the server catalog and the default database instance.
func Open(opts db.Options) (*Server, error) {
	return OpenWithOptions(opts, ServerOptions{AuditLogger: opts.AuditLogger})
}

// OpenWithOptions opens the server with database and server-specific options.
func OpenWithOptions(opts db.Options, serverOpts ServerOptions) (*Server, error) {
	rootDir := strings.TrimSpace(opts.DataDir)
	if rootDir == "" {
		rootDir = db.DefaultDatabaseOptions().DataDir
	}
	catalog, err := openCatalog(rootDir)
	if err != nil {
		return nil, err
	}
	accountDir := filepath.Join(rootDir, "accounts")
	accountMeta, err := accountstore.NewAccountStore(accountDir)
	if err != nil {
		return nil, fmt.Errorf("open global account metadata: %w", err)
	}
	if serverOpts.SessionIdleTimeout == 0 {
		serverOpts.SessionIdleTimeout = serverOpts.AuthTokenTTL
	}
	var owned *db.Catalog
	if opts.Catalog == nil {
		owned, err = db.OpenCatalog(filepath.Join(rootDir, "catalog"))
		if err != nil {
			accountMeta.Close()
			return nil, err
		}
		opts.Catalog = owned
	}
	s := &Server{
		ownedCatalog:       owned,
		rootDir:            rootDir,
		template:           opts,
		defaultName:        defaultDatabaseName,
		catalog:            catalog,
		accountAuth:        auth.NewAccountService(accountMeta.UserRepository(), serverOpts.AuthEnabled, serverOpts.SessionIdleTimeout),
		accountMeta:        accountMeta,
		registry:           make(map[string]*registryEntry),
		closeDone:          make(chan struct{}),
		lifecycleListeners: make(map[uint64]func(DatabaseLifecycleEvent)),
	}
	s.accountAuth.SetAuditLogger(serverOpts.AuditLogger)
	s.cond = sync.NewCond(&s.mu)
	exists, err := catalog.Exists(defaultDatabaseName)
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	if exists {
		_, err = s.getOrOpen(defaultDatabaseName, false)
	} else {
		err = s.CreateDatabase(defaultDatabaseName)
	}
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Server) CreateDatabase(name string) error {
	s.deploymentMu.RLock()
	defer s.deploymentMu.RUnlock()
	name = strings.TrimSpace(name)
	if !validDatabaseName(name) {
		return ErrInvalidDatabaseName
	}
	entry, err := s.reserveOpening(name, true)
	if err != nil {
		return err
	}
	dbDir, err := s.catalog.CreateDir(name)
	if err == nil {
		entry.database, err = s.openDatabaseAt(name, dbDir)
	}
	if err != nil && dbDir != "" {
		err = errors.Join(err, s.catalog.Delete(name))
	}
	_, err = s.finishOpening(name, entry, err)
	if err == nil {
		s.notifyDatabaseLifecycle(DatabaseLifecycleEvent{Type: DatabaseCreated, Name: name})
	}
	return err
}

// AcquireDatabase opens and pins a database for the lifetime of one request or session.
func (s *Server) AcquireDatabase(name string) (*Lease, error) {
	database, err := s.getOrOpen(name, true)
	if err != nil {
		return nil, err
	}
	return &Lease{Database: database, server: s, name: strings.TrimSpace(name)}, nil
}

// AccountAuth returns the global account authentication service.
func (s *Server) AccountAuth() (*auth.AccountService, error) {
	if s == nil {
		return nil, ErrServerClosed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrServerClosed
	}
	return s.accountAuth, nil
}

func (s *Server) ListDatabases() ([]string, error) {
	if s == nil {
		return nil, ErrServerClosed
	}
	return s.catalog.List()
}

// DeleteDatabase refuses deletion while a request/session lease is active.
func (s *Server) DeleteDatabase(name string) error {
	s.deploymentMu.RLock()
	defer s.deploymentMu.RUnlock()
	name = strings.TrimSpace(name)
	if !validDatabaseName(name) {
		return ErrInvalidDatabaseName
	}
	if name == s.defaultName {
		return ErrCannotDeleteDefault
	}
	for {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return ErrServerClosed
		}
		entry := s.registry[name]
		if entry != nil && entry.opening != nil {
			ready := entry.opening
			s.mu.Unlock()
			<-ready
			continue
		}
		if entry != nil && entry.leases > 0 {
			s.mu.Unlock()
			return fmt.Errorf("%w: %s", ErrDatabaseBusy, name)
		}
		if entry == nil {
			entry = &registryEntry{}
			s.registry[name] = entry
		}
		entry.closing = true
		s.mu.Unlock()

		exists, err := s.catalog.Exists(name)
		if err == nil && !exists {
			err = fmt.Errorf("%w: %s", ErrDatabaseNotFound, name)
		}
		if err == nil && entry.database != nil {
			err = entry.database.Close()
		}
		if err == nil {
			err = s.accountAuth.DeleteDatabasePermissions(context.Background(), name)
		}
		if err == nil {
			err = s.catalog.Delete(name)
		}
		s.mu.Lock()
		delete(s.registry, name)
		s.cond.Broadcast()
		s.mu.Unlock()
		if err == nil {
			s.notifyDatabaseLifecycle(DatabaseLifecycleEvent{Type: DatabaseDeleted, Name: name})
		}
		return err
	}
}

// Close waits until leases drain and all registered databases close.
func (s *Server) Close() error {
	return s.CloseContext(context.Background())
}

// CloseContext prevents new leases and waits for asynchronous shutdown or ctx.
func (s *Server) CloseContext(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.cond.Broadcast()
		s.mu.Unlock()
		go s.finishClose()
	})
	select {
	case <-s.closeDone:
		return s.closeErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Server) finishClose() {
	s.mu.Lock()
	for s.hasOpeningOrLeasedEntries() {
		s.cond.Wait()
	}
	names := make([]string, 0, len(s.registry))
	for name, entry := range s.registry {
		if entry.database != nil {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	databases := make([]*db.Database, 0, len(names))
	for _, name := range names {
		databases = append(databases, s.registry[name].database)
	}
	s.registry = make(map[string]*registryEntry)
	s.mu.Unlock()

	var errs []error
	for i, database := range databases {
		if err := database.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close database %s: %w", names[i], err))
		}
	}
	if s.ownedCatalog != nil {
		errs = append(errs, s.ownedCatalog.Close())
	}
	if err := s.accountMeta.Close(); err != nil {
		errs = append(errs, fmt.Errorf("close global account metadata: %w", err))
	}
	s.closeErr = errors.Join(errs...)
	close(s.closeDone)
}

func (s *Server) getOrOpen(name string, lease bool) (*db.Database, error) {
	name = strings.TrimSpace(name)
	if !validDatabaseName(name) {
		return nil, ErrInvalidDatabaseName
	}
	for {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return nil, ErrServerClosed
		}
		if entry := s.registry[name]; entry != nil {
			if entry.closing {
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: %s", ErrDatabaseBusy, name)
			}
			if entry.opening != nil {
				ready := entry.opening
				s.mu.Unlock()
				<-ready
				continue
			}
			if lease {
				entry.leases++
			}
			database := entry.database
			s.mu.Unlock()
			return database, nil
		}
		entry := &registryEntry{opening: make(chan struct{})}
		s.registry[name] = entry
		s.mu.Unlock()

		exists, err := s.catalog.Exists(name)
		if err == nil && !exists {
			err = fmt.Errorf("%w: %s", ErrDatabaseNotFound, name)
		}
		if err == nil {
			entry.database, err = s.openDatabaseAt(name, s.catalog.databaseDir(name))
		}
		database, err := s.finishOpening(name, entry, err)
		if err != nil {
			return nil, err
		}
		if lease {
			s.mu.Lock()
			current := s.registry[name]
			if current == entry && !entry.closing && !s.closed {
				entry.leases++
				s.mu.Unlock()
				return database, nil
			}
			s.mu.Unlock()
			return nil, ErrServerClosed
		}
		return database, nil
	}
}

func (s *Server) reserveOpening(name string, create bool) (*registryEntry, error) {
	for {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return nil, ErrServerClosed
		}
		if entry := s.registry[name]; entry != nil {
			if entry.opening != nil {
				ready := entry.opening
				s.mu.Unlock()
				<-ready
				continue
			}
			s.mu.Unlock()
			if create {
				return nil, fmt.Errorf("%w: %s", ErrDatabaseExists, name)
			}
			return entry, nil
		}
		entry := &registryEntry{opening: make(chan struct{})}
		s.registry[name] = entry
		s.mu.Unlock()
		return entry, nil
	}
}

func (s *Server) finishOpening(name string, entry *registryEntry, openErr error) (*db.Database, error) {
	s.mu.Lock()
	if openErr != nil {
		delete(s.registry, name)
	}
	ready := entry.opening
	entry.opening = nil
	if ready != nil {
		close(ready)
	}
	s.cond.Broadcast()
	closed := s.closed
	database := entry.database
	if closed && openErr == nil {
		delete(s.registry, name)
	}
	s.mu.Unlock()
	if closed && openErr == nil {
		openErr = errors.Join(ErrServerClosed, database.Close())
	}
	if openErr != nil {
		return nil, openErr
	}
	return database, nil
}

func (s *Server) release(name string) {
	s.mu.Lock()
	if entry := s.registry[name]; entry != nil && entry.leases > 0 {
		entry.leases--
	}
	s.cond.Broadcast()
	s.mu.Unlock()
}

func (s *Server) hasOpeningOrLeasedEntries() bool {
	for _, entry := range s.registry {
		if entry.opening != nil || entry.leases > 0 {
			return true
		}
	}
	return false
}

func (s *Server) openDatabaseAt(name, dbDir string) (*db.Database, error) {
	opts := s.template
	opts.DataDir = dbDir
	opts.DatabaseID = name
	if opts.ColdStorage.Enabled {
		defaultColdDir := filepath.Join(s.rootDir, "cold")
		if strings.TrimSpace(opts.ColdStorage.LocalDir) == "" || opts.ColdStorage.LocalDir == defaultColdDir {
			opts.ColdStorage.LocalDir = filepath.Join(dbDir, "cold")
		}
	}
	database, err := db.OpenDatabase(opts)
	if err != nil {
		return nil, fmt.Errorf("open database %s: %w", name, err)
	}
	return database, nil
}

func validDatabaseName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for i, r := range name {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			continue
		}
		if i > 0 && (r == '-' || r == '_') {
			continue
		}
		return false
	}
	return true
}

func ValidateDatabaseName(name string) error {
	if !validDatabaseName(strings.TrimSpace(name)) {
		return ErrInvalidDatabaseName
	}
	return nil
}

// Backup pins database membership and leases until Storage finishes the group.
func (s *Server) Backup(ctx context.Context, dest string) error {
	s.deploymentMu.Lock()
	defer s.deploymentMu.Unlock()
	names, err := s.ListDatabases()
	if err != nil {
		return err
	}
	databases := map[string]*db.Database{}
	for _, name := range names {
		l, err := s.AcquireDatabase(name)
		if err != nil {
			return err
		}
		defer l.Release()
		databases[name] = l.Database
	}
	return db.BackupDeployment(ctx, s.template.Catalog, databases, dest)
}
