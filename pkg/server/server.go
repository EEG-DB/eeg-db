package server

import (
	"github.com/eegdb/eegdb/pkg/db"
)

// Server owns one or more database instances.
// The first cut keeps a single default Database underneath the process.
type Server struct {
	database *db.Database
}

// Open opens the default database instance for the server.
func Open(opts db.Options) (*Server, error) {
	database, err := db.Open(opts)
	if err != nil {
		return nil, err
	}
	return &Server{database: database}, nil
}

// Database returns the default database instance.
func (s *Server) Database() *db.Database {
	if s == nil {
		return nil
	}
	return s.database
}

// Close closes all server-owned resources.
func (s *Server) Close() error {
	if s == nil || s.database == nil {
		return nil
	}
	return s.database.Close()
}
