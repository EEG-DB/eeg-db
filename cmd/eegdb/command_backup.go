package main

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb/pkg/db"
)

func runBackup(dbOpts db.Options, destDir string) (*db.BackupManifest, error) {
	d, err := db.Open(dbOpts)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	defer d.Close()
	return d.Backup(context.Background(), destDir)
}
