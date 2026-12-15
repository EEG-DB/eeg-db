// Package accountstore persists global EEGDB accounts and sessions.
package accountstore

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const defaultBusyTimeout = 5 * time.Second

// sqliteOptions controls SQLite connection behavior.
type sqliteOptions struct {
	BusyTimeout  time.Duration
	MaxOpenConns int
	MaxIdleConns int
	ForeignKeys  bool
}

// sqliteHandle owns one SQLite connection pool and coordinates writes with
// maintenance operations such as WAL checkpoints.
type sqliteHandle struct {
	db   *sql.DB
	gate sync.RWMutex
}

// openSQLite opens a SQLite handle with the project's required pragmas.
//
// Pragmas are encoded in the DSN so modernc applies connection-scoped settings
// such as busy_timeout to every pooled connection.
func openSQLite(ctx context.Context, path string, options sqliteOptions) (*sqliteHandle, error) {
	if options.BusyTimeout <= 0 {
		options.BusyTimeout = defaultBusyTimeout
	}
	if options.MaxOpenConns <= 0 {
		options.MaxOpenConns = 4
	}
	if options.MaxIdleConns <= 0 || options.MaxIdleConns > options.MaxOpenConns {
		options.MaxIdleConns = options.MaxOpenConns
	}

	dsn := connectionString(path, options)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(options.MaxOpenConns)
	db.SetMaxIdleConns(options.MaxIdleConns)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}
	return &sqliteHandle{db: db}, nil
}

func connectionString(path string, options sqliteOptions) string {
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		absolutePath = path
	}
	// A drive in the authority position (file://C:/...) is not a local file.
	localPath := filepath.ToSlash(absolutePath)
	if len(localPath) >= 3 && localPath[1:3] == ":/" && filepath.IsAbs(absolutePath) {
		localPath = "/" + localPath
	}
	params := url.Values{}
	params.Add("_pragma", "journal_mode(WAL)")
	params.Add("_pragma", "synchronous(NORMAL)")
	params.Add("_pragma", "busy_timeout("+strconv.FormatInt(options.BusyTimeout.Milliseconds(), 10)+")")
	if options.ForeignKeys {
		params.Add("_pragma", "foreign_keys(1)")
	}
	return (&url.URL{
		Scheme:   "file",
		Path:     localPath,
		RawQuery: params.Encode(),
	}).String()
}

// Update executes fn in a write transaction and prevents checkpoints from
// starting until the transaction completes.
func (h *sqliteHandle) Update(ctx context.Context, fn func(*sql.Tx) error) error {
	h.gate.RLock()
	defer h.gate.RUnlock()

	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin sqlite transaction: %w", err)
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit sqlite transaction: %w", err)
	}
	return nil
}

// View executes fn in a read-only transaction so related queries observe one
// SQLite snapshot.
func (h *sqliteHandle) View(ctx context.Context, fn func(*sql.Tx) error) error {
	h.gate.RLock()
	defer h.gate.RUnlock()

	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("begin sqlite read transaction: %w", err)
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit sqlite read transaction: %w", err)
	}
	return nil
}

// Checkpoint flushes the WAL into the main database and truncates the WAL file.
func (h *sqliteHandle) Checkpoint(ctx context.Context) error {
	h.gate.Lock()
	defer h.gate.Unlock()
	if _, err := h.db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		return fmt.Errorf("checkpoint sqlite WAL: %w", err)
	}
	return nil
}

// Close closes the owned connection pool after active writes complete.
func (h *sqliteHandle) Close() error {
	if h == nil || h.db == nil {
		return nil
	}
	h.gate.Lock()
	defer h.gate.Unlock()
	return h.db.Close()
}

func (h *sqliteHandle) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	h.gate.RLock()
	defer h.gate.RUnlock()
	return h.db.ExecContext(ctx, query, args...)
}

func (h *sqliteHandle) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return h.db.QueryContext(ctx, query, args...)
}

func (h *sqliteHandle) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return h.db.QueryRowContext(ctx, query, args...)
}
