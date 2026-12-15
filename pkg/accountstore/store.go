package accountstore

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

const accountDBFile = "meta.db"

// AccountStore owns global account persistence independently of database metadata.
type AccountStore struct {
	db *sqliteHandle
}

// NewAccountStore opens the global account SQLite store beneath basePath.
func NewAccountStore(basePath string) (*AccountStore, error) {
	if err := os.MkdirAll(basePath, 0o700); err != nil {
		return nil, fmt.Errorf("create account store directory: %w", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(basePath, 0o700); err != nil {
			return nil, fmt.Errorf("secure account store directory: %w", err)
		}
	}
	dbPath := filepath.Join(basePath, accountDBFile)
	db, err := openSQLite(context.Background(), dbPath, sqliteOptions{ForeignKeys: true})
	if err != nil {
		return nil, err
	}
	if err := initializeAccountSchema(context.Background(), db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("initialize account store: %w", err)
	}
	// Windows inherits directory ACLs. Chmod only toggles read-only and
	// reopening SQLite's mapped -shm file can fail with a sharing violation.
	if runtime.GOOS != "windows" {
		for _, path := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
			if err := os.Chmod(path, 0o600); err != nil && !os.IsNotExist(err) {
				_ = db.Close()
				return nil, fmt.Errorf("secure account store file: %w", err)
			}
		}
	}
	return &AccountStore{db: db}, nil
}

// Close releases the global account store.
func (s *AccountStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}
