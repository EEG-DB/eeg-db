package main

import (
	"errors"
	"fmt"

	"github.com/eegdb/eegdb/internal/bootstrap"
	"github.com/eegdb/eegdb/pkg/config"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/logging"
)

// withCommandDatabase owns the database lifecycle for one-shot CLI commands.
// Background maintenance is disabled because these commands have a bounded
// lifetime and perform their work synchronously.
func withCommandDatabase(cfg config.Config, logFiles *logging.Manager, action func(*db.DB) error) (err error) {
	opts, err := bootstrap.DBOptions(cfg)
	if err != nil {
		return err
	}
	opts.FlushInterval = 0
	opts.GCInterval = 0
	opts.CompactionInterval = 0
	opts.AuditLogger = logFiles.AuditLogger()

	database, err := db.Open(opts)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() {
		err = errors.Join(err, database.Close())
	}()
	return action(database)
}
