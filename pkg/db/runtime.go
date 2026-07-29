package db

import (
	"context"

	"github.com/eegdb/eegdb/pkg/audit"
	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/engine"
	"github.com/eegdb/eegdb/pkg/meta"
)

// Runtime exposes process-facing database capabilities without adding
// operational concerns to the storage facade.
type Runtime struct {
	databaseID string
	dataDir    string
	store      *meta.Store
	memtables  *engine.MemTableManager
	auditLog   *audit.Logger
	auth       *auth.Service
}

// Runtime returns the operational view associated with this database.
func (db *Database) Runtime() *Runtime {
	return db.runtime
}

// Auth returns the API token authentication service.
func (r *Runtime) Auth() *auth.Service {
	return r.auth
}

// Audit records an operation in the configured audit log.
func (r *Runtime) Audit(action, studyID string, detail map[string]interface{}) {
	enriched := make(map[string]interface{}, len(detail)+1)
	for key, value := range detail {
		enriched[key] = value
	}
	if _, ok := enriched["database_id"]; !ok {
		enriched["database_id"] = r.databaseID
	}
	r.auditLog.Log(action, studyID, enriched)
}

// DataDir returns the database data directory.
func (r *Runtime) DataDir() string {
	return r.dataDir
}

// Stats returns database statistics.
func (r *Runtime) Stats(ctx context.Context) (map[string]interface{}, error) {
	studies, err := r.store.Count(ctx)
	if err != nil {
		return nil, err
	}
	indexStats, err := r.store.IndexStats(ctx)
	if err != nil {
		return nil, err
	}
	storageStats, err := r.StorageStats(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"studies":       studies,
		"index_stats":   indexStats,
		"storage_stats": storageStats,
		"data_dir":      r.dataDir,
	}, nil
}

// StorageStats returns lightweight SSTable reference statistics from metadata.
func (r *Runtime) StorageStats(ctx context.Context) (map[string]interface{}, error) {
	stats, err := r.store.SSTableStats(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"referenced_sstables":  stats.Referenced,
		"tombstoned_sstables":  stats.Tombstoned,
		"remote_only_sstables": stats.RemoteOnly,
		"referenced_bytes":     stats.ActiveBytes,
	}, nil
}

// MemTableStats returns memtable statistics for all studies.
func (r *Runtime) MemTableStats() map[string]interface{} {
	studyIDs := r.memtables.GetAllStudyIDs()
	sizes := make(map[string]int64)
	records := make(map[string]int64)
	for _, id := range studyIDs {
		sizes[id] = r.memtables.GetMemTableSize(id)
		records[id] = r.memtables.GetMemTableRecordCount(id)
	}
	return map[string]interface{}{
		"study_count": len(studyIDs),
		"sizes":       sizes,
		"records":     records,
	}
}
