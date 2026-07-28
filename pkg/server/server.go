package server

import (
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

// Server owns one or more database instances rooted under a single data directory.
type Server struct {
	rootDir      string
	template     db.Options
	defaultName  string
	mu           sync.RWMutex
	databases    map[string]*db.Database
	databaseDirs map[string]string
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
		rootDir:      rootDir,
		template:     opts,
		defaultName:  defaultDatabaseName,
		databases:    make(map[string]*db.Database),
		databaseDirs: make(map[string]string),
	}
	if _, err := s.openDatabaseLocked(defaultDatabaseName); err != nil {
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
	return s.databases[normalizeDatabaseName(name)]
}

// OpenDatabase opens or creates a named database under the server root.
func (s *Server) OpenDatabase(name string) (*db.Database, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.openDatabaseLocked(name)
}

// ListDatabases returns the set of open databases, sorted by name.
func (s *Server) ListDatabases() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	names := make([]string, 0, len(s.databases))
	for name := range s.databases {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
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
	name = normalizeDatabaseName(name)
	if name == "" {
		return nil, fmt.Errorf("database name is required")
	}
	if existing, ok := s.databases[name]; ok {
		return existing, nil
	}

	dbDir := s.databaseDir(name)
	if err := os.MkdirAll(dbDir, 0755); err != nil {
		return nil, fmt.Errorf("create database dir %s: %w", name, err)
	}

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
	s.databaseDirs[name] = dbDir
	return database, nil
}

func (s *Server) databaseDir(name string) string {
	return filepath.Join(s.rootDir, databasesDirName, name)
}

func normalizeDatabaseName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	if strings.Contains(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "..") {
		return ""
	}
	return name
}
