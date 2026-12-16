// Package platform stores project data separately from individual signal catalogs.
package platform

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	_ "modernc.org/sqlite"
)

func Open(root string) (*sql.DB, error) {
	dir := filepath.Join(root, "platform")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "platform.db"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec("PRAGMA busy_timeout=5000; PRAGMA journal_mode=WAL; PRAGMA foreign_keys=ON; PRAGMA synchronous=FULL;")
	if err == nil {
		err = initPeople(db)
	}
	if err == nil {
		err = InitAnnotations(db)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

var keyMu sync.Mutex

// DatabaseKey binds metadata to both the database name and its lifetime.
func DatabaseKey(name, dir string) (string, error) {
	keyMu.Lock()
	defer keyMu.Unlock()
	path := filepath.Join(dir, "platform.id")
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		b = []byte(rand.Text())
		err = os.WriteFile(path, b, 0600)
	}
	if err != nil {
		return "", err
	}
	if len(b) < 26 || len(b) > 128 {
		return "", fmt.Errorf("invalid platform id")
	}
	return name + ":" + string(b), nil
}
