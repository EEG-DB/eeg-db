package main

import (
	"context"

	db "github.com/EEG-DB/eegdb-storage/pkg/storage"
)

type backupCommandService interface {
	Backup(ctx context.Context, destDir string) (*db.BackupManifest, error)
}

func runBackup(ctx context.Context, service backupCommandService, destDir string) (*db.BackupManifest, error) {
	return service.Backup(ctx, destDir)
}
