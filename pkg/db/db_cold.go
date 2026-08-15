package db

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/sstable"
)

func (db *Database) openSSTableReader(ref domain.SSTableRef) (*sstable.Reader, error) {
	path, err := db.ensureSSTableLocal(ref)
	if err != nil {
		return nil, err
	}
	return db.sstableFiles.Open(path)
}

func (db *Database) ensureSSTableLocal(ref domain.SSTableRef) (string, error) {
	if ref.FilePath != "" {
		exists, err := db.sstableFiles.Exists(ref.FilePath)
		if err != nil {
			return "", fmt.Errorf("inspect local sstable %s: %w", ref.FilePath, err)
		}
		if exists {
			return ref.FilePath, nil
		}
	}
	if ref.RemoteKey == "" || db.coldStore == nil {
		if ref.FilePath != "" {
			return "", fmt.Errorf("sstable not found: %s", ref.FilePath)
		}
		return "", fmt.Errorf("sstable %q not local and no remote key", ref.FilePath)
	}
	localPath := ref.FilePath
	if localPath == "" {
		localPath = filepath.Join(db.dataDir, "sstables", "cache", filepath.Base(ref.RemoteKey))
	}
	exists, err := db.sstableFiles.Exists(localPath)
	if err != nil {
		return "", fmt.Errorf("inspect cached sstable %s: %w", localPath, err)
	}
	if exists {
		return localPath, nil
	}
	if err := os.MkdirAll(filepath.Dir(localPath), 0755); err != nil {
		return "", err
	}
	if err := db.coldStore.Download(context.Background(), ref.RemoteKey, localPath); err != nil {
		return "", fmt.Errorf("cold download %s: %w", ref.RemoteKey, err)
	}
	db.logger.Info("sstable pulled from cold storage", "key", ref.RemoteKey, "path", localPath)
	return localPath, nil
}

func (db *Database) maybeOffloadSSTable(ctx context.Context, studyID string, ref *domain.SSTableRef) error {
	if db.coldStore == nil || db.opts.ColdOffloadLevel <= 0 {
		return nil
	}
	if ref.Level < db.opts.ColdOffloadLevel || ref.RemoteKey != "" {
		return nil
	}
	if ref.FilePath == "" {
		return nil
	}
	key := studyID + "/" + filepath.Base(ref.FilePath)
	if err := db.coldStore.Upload(ctx, ref.FilePath, key); err != nil {
		return fmt.Errorf("cold upload: %w", err)
	}
	ref.RemoteKey = key
	db.logger.Info("sstable offloaded to cold storage", "study_id", studyID, "key", key)
	return nil
}
