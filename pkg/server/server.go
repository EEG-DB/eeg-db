package server

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/eegdb/eegdb/pkg/db"
)

const (
	defaultDatabaseName = "default"
	databasesDirName    = "databases"
)

var (
	ErrDatabaseExists      = errors.New("database already exists")
	ErrDatabaseNotFound    = errors.New("database not found")
	ErrCannotDeleteDefault = errors.New("default database cannot be deleted")
	ErrInvalidDatabaseName = errors.New("invalid database name")
)

// Server owns one or more database instances rooted under a single data directory.
type Server struct {
	rootDir     string
	template    db.Options
	defaultName string
	mu          sync.RWMutex
	databases   map[string]*db.Database
}

// Open opens the server root and the default database instance.
func Open(opts db.Options) (*Server, error) {
	rootDir := opts.DataDir
	if strings.TrimSpace(rootDir) == "" {
		rootDir = db.DefaultOptions().DataDir
	}
	if err := os.MkdirAll(filepath.Join(rootDir, databasesDirName), 0755); err != nil {
		return nil, fmt.Errorf("create server data dir: %w", err)
	}

	s := &Server{
		rootDir:     rootDir,
		template:    opts,
		defaultName: defaultDatabaseName,
		databases:   make(map[string]*db.Database),
	}
	if _, err := os.Stat(s.databaseDir(defaultDatabaseName)); errors.Is(err, os.ErrNotExist) {
		if _, err := s.createDatabaseLocked(defaultDatabaseName); err != nil {
			_ = s.Close()
			return nil, err
		}
	} else if err != nil {
		return nil, fmt.Errorf("inspect default database: %w", err)
	} else if _, err := s.openDatabaseLocked(defaultDatabaseName); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

// Database returns the default database instance.
func (s *Server) Database() *db.Database {
	if s == nil {
		return nil
	}
	return s.DatabaseByName(s.defaultName)
}

// DatabaseByName returns an already-open database instance by name.
func (s *Server) DatabaseByName(name string) *db.Database {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.databases[strings.TrimSpace(name)]
}

// CreateDatabase creates and opens a named database under the server root.
func (s *Server) CreateDatabase(name string) (*db.Database, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.createDatabaseLocked(name)
}

// OpenDatabase opens an existing named database under the server root.
func (s *Server) OpenDatabase(name string) (*db.Database, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.openDatabaseLocked(name)
}

// ListDatabases returns the persisted databases, sorted by name.
func (s *Server) ListDatabases() ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entries, err := os.ReadDir(filepath.Join(s.rootDir, databasesDirName))
	if err != nil {
		return nil, fmt.Errorf("list databases: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || !validDatabaseName(entry.Name()) {
			continue
		}
		if info, err := os.Stat(s.databaseMetadataPath(entry.Name())); err == nil && !info.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// DeleteDatabase closes and permanently removes a named database.
func (s *Server) DeleteDatabase(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	name = strings.TrimSpace(name)
	if !validDatabaseName(name) {
		return ErrInvalidDatabaseName
	}
	if name == s.defaultName {
		return ErrCannotDeleteDefault
	}
	dbDir := s.databaseDir(name)
	if _, err := os.Stat(s.databaseMetadataPath(name)); errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: %s", ErrDatabaseNotFound, name)
	} else if err != nil {
		return fmt.Errorf("inspect database %s: %w", name, err)
	}
	if database := s.databases[name]; database != nil {
		if err := database.Close(); err != nil {
			return fmt.Errorf("close database %s: %w", name, err)
		}
		delete(s.databases, name)
	}
	if err := os.RemoveAll(dbDir); err != nil {
		return fmt.Errorf("delete database %s: %w", name, err)
	}
	return nil
}

// Close closes all open databases owned by the server.
func (s *Server) Close() error {
	if s == nil {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	names := make([]string, 0, len(s.databases))
	for name := range s.databases {
		names = append(names, name)
	}
	sort.Strings(names)

	var errs []error
	for _, name := range names {
		if err := s.databases[name].Close(); err != nil {
			errs = append(errs, fmt.Errorf("close database %s: %w", name, err))
		}
		delete(s.databases, name)
	}
	if len(errs) > 0 {
		return fmt.Errorf("server close: %v", errs)
	}
	return nil
}

func (s *Server) openDatabaseLocked(name string) (*db.Database, error) {
	name = strings.TrimSpace(name)
	if !validDatabaseName(name) {
		return nil, ErrInvalidDatabaseName
	}
	if existing, ok := s.databases[name]; ok {
		return existing, nil
	}

	dbDir := s.databaseDir(name)
	if _, err := os.Stat(s.databaseMetadataPath(name)); errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", ErrDatabaseNotFound, name)
	} else if err != nil {
		return nil, fmt.Errorf("inspect database %s: %w", name, err)
	}
	return s.openDatabaseAtLocked(name, dbDir)
}

func (s *Server) createDatabaseLocked(name string) (*db.Database, error) {
	name = strings.TrimSpace(name)
	if !validDatabaseName(name) {
		return nil, ErrInvalidDatabaseName
	}
	dbDir := s.databaseDir(name)
	if _, err := os.Stat(dbDir); err == nil {
		return nil, fmt.Errorf("%w: %s", ErrDatabaseExists, name)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect database %s: %w", name, err)
	}
	if err := os.Mkdir(dbDir, 0755); err != nil {
		return nil, fmt.Errorf("create database dir %s: %w", name, err)
	}
	database, err := s.openDatabaseAtLocked(name, dbDir)
	if err != nil {
		_ = os.RemoveAll(dbDir)
		return nil, err
	}
	return database, nil
}

func (s *Server) openDatabaseAtLocked(name, dbDir string) (*db.Database, error) {
	opts := s.template
	opts.DataDir = dbDir
	if opts.ColdStorage.Enabled {
		defaultColdDir := filepath.Join(s.rootDir, "cold")
		if strings.TrimSpace(opts.ColdStorage.LocalDir) == "" || opts.ColdStorage.LocalDir == defaultColdDir {
			opts.ColdStorage.LocalDir = filepath.Join(dbDir, "cold")
		}
	}

	database, err := db.Open(opts)
	if err != nil {
		return nil, fmt.Errorf("open database %s: %w", name, err)
	}
	s.databases[name] = database
	return database, nil
}

func (s *Server) databaseDir(name string) string {
	return filepath.Join(s.rootDir, databasesDirName, name)
}

func (s *Server) databaseMetadataPath(name string) string {
	return filepath.Join(s.databaseDir(name), "meta", "meta.db")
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

// ValidateDatabaseName validates a database name used in a server data path.
func ValidateDatabaseName(name string) error {
	if !validDatabaseName(strings.TrimSpace(name)) {
		return ErrInvalidDatabaseName
	}
	return nil
}
