package meta

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	sqliteinfra "github.com/eegdb/eegdb/internal/sqlite"
)

// AccountStore owns process-scoped account persistence independently of any
// database's metadata.
type AccountStore struct {
	db *sqliteinfra.Handle
}

// NewAccountStore opens the process account SQLite store beneath basePath.
func NewAccountStore(basePath string) (*AccountStore, error) {
	if err := os.MkdirAll(basePath, 0o750); err != nil {
		return nil, fmt.Errorf("create account store directory: %w", err)
	}
	db, err := sqliteinfra.Open(context.Background(), filepath.Join(basePath, metaDBFile), sqliteinfra.Options{})
	if err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(context.Background(), userSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("initialize account store: %w", err)
	}
	return &AccountStore{db: db}, nil
}

// Close releases the process account store.
func (s *AccountStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}
