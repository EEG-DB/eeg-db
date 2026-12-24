package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"

	db "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/EEG-DB/eeg-db/internal/bootstrap"
	"github.com/EEG-DB/eeg-db/pkg/config"
	"github.com/EEG-DB/eeg-db/pkg/logging"
	"github.com/EEG-DB/eeg-db/pkg/server"
)

// withCommandDatabase owns the database lifecycle for one-shot CLI commands.
// Background maintenance is disabled because these commands have a bounded
// lifetime and perform their work synchronously.
func withCommandDatabase(cfg config.Config, logFiles *logging.Manager, databaseName string, action func(*db.Database) error) error {
	return withCommandServer(cfg, logFiles, func(serverInstance *server.Server) error {
		lease, err := serverInstance.AcquireDatabase(databaseName)
		if err != nil {
			return err
		}
		defer lease.Release()
		return action(lease.Database)
	})
}

func withCommandServer(cfg config.Config, logFiles *logging.Manager, action func(*server.Server) error) (err error) {
	opts, err := bootstrap.DBOptions(cfg)
	if err != nil {
		return err
	}
	opts.FlushInterval = 0
	opts.GCInterval = 0
	opts.CompactionInterval = 0
	opts.AuditLogger = logFiles.AuditLogger()
	serverOpts, err := bootstrap.ServerOptions(cfg)
	if err != nil {
		return err
	}
	serverOpts.AuditLogger = logFiles.AuditLogger()
	serverInstance, err := server.OpenWithOptions(opts, serverOpts)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() {
		err = errors.Join(err, serverInstance.Close())
	}()
	return action(serverInstance)
}

func runDatabaseCLI(databaseServer *server.Server, action databaseAction, name string, out io.Writer) error {
	switch action {
	case databaseCreate:
		if err := databaseServer.CreateDatabase(name); err != nil {
			return err
		}
		fmt.Fprintf(out, "Database created: %s\n", name)
	case databaseList:
		names, err := databaseServer.ListDatabases()
		if err != nil {
			return err
		}
		for _, databaseName := range names {
			fmt.Fprintln(out, databaseName)
		}
	case databaseDelete:
		if err := databaseServer.DeleteDatabase(name); err != nil {
			return err
		}
		fmt.Fprintf(out, "Database deleted: %s\n", name)
	default:
		return fmt.Errorf("unknown database action %q", action)
	}
	return nil
}

func databaseRestoreDir(rootDir, databaseName string) (string, error) {
	if err := server.ValidateDatabaseName(databaseName); err != nil {
		return "", err
	}
	return filepath.Join(rootDir, "databases", databaseName), nil
}
