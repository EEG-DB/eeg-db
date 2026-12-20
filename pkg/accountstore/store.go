package accountstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

const accountDBFile = "meta.db"

// AccountStore owns global account persistence independently of database metadata.
type AccountStore struct {
	db   *sqliteHandle
	lock *os.File
}

// NewAccountStore opens the global account SQLite store beneath basePath.
func NewAccountStore(basePath string) (*AccountStore, error) {
	return openAccountStore(basePath, false)
}

// OpenOffline requires an existing account database and excludes normal opens.
func OpenOffline(basePath string) (*AccountStore, error) {
	if _, err := os.Stat(filepath.Join(basePath, accountDBFile)); err != nil {
		return nil, err
	}
	return openAccountStore(basePath, true)
}

func openAccountStore(basePath string, exclusive bool) (store *AccountStore, err error) {
	if err := os.MkdirAll(basePath, 0o700); err != nil {
		return nil, fmt.Errorf("create account store directory: %w", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(basePath, 0o700); err != nil {
			return nil, fmt.Errorf("secure account store directory: %w", err)
		}
	}
	lock, err := os.OpenFile(filepath.Join(basePath, "accounts.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	defer func() {
		if store == nil {
			_ = lock.Close()
		}
	}()
	if err := lockAccounts(lock, exclusive); err != nil {
		return nil, fmt.Errorf("cannot lock accounts; stop EEGDB and other account commands: %w", err)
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
	return &AccountStore{db: db, lock: lock}, nil
}

// Close releases the global account store.
func (s *AccountStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return errors.Join(s.db.Close(), s.lock.Close())
}
