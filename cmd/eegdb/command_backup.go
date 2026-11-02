package main

import (
	"context"

	"github.com/eegdb/eegdb-storage/pkg/db"
)

type backupCommandService interface {
	Backup(ctx context.Context, destDir string) (*db.BackupManifest, error)
}

func runBackup(ctx context.Context, service backupCommandService, destDir string) (*db.BackupManifest, error) {
	return service.Backup(ctx, destDir)
}
