package db

import (
	"context"

	"github.com/eegdb/eegdb/pkg/audit"
	"github.com/eegdb/eegdb/pkg/auth"
)

// Runtime exposes process-facing database capabilities without adding
// operational concerns to the storage facade.
type Runtime struct {
	database *Database
	auditLog *audit.Logger
	auth     *auth.Service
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
	r.auditLog.Log(action, studyID, detail)
}

// DataDir returns the database data directory.
func (r *Runtime) DataDir() string {
	return r.database.dataDir
}

// Stats returns database statistics.
func (r *Runtime) Stats(ctx context.Context) map[string]interface{} {
	return map[string]interface{}{
		"studies":       r.database.store.Count(ctx),
		"index_stats":   r.database.index.Stats(ctx),
		"storage_stats": r.StorageStats(ctx),
		"data_dir":      r.database.dataDir,
	}
}

// StorageStats returns lightweight SSTable reference statistics from metadata.
func (r *Runtime) StorageStats(ctx context.Context) map[string]interface{} {
	referenced := 0
	tombstoned := 0
	remoteOnly := 0
	var bytes int64
	for _, study := range r.database.store.GetAll(ctx) {
		for _, ref := range study.SSTableFiles {
			if ref.Tombstone {
				tombstoned++
				continue
			}
			referenced++
			bytes += ref.DataSize
			if ref.RemoteKey != "" {
				remoteOnly++
			}
		}
	}
	return map[string]interface{}{
		"referenced_sstables":  referenced,
		"tombstoned_sstables":  tombstoned,
		"remote_only_sstables": remoteOnly,
		"referenced_bytes":     bytes,
	}
}

// MemTableStats returns memtable statistics for all studies.
func (r *Runtime) MemTableStats() map[string]interface{} {
	studyIDs := r.database.memtables.GetAllStudyIDs()
	sizes := make(map[string]int64)
	records := make(map[string]int64)
	for _, id := range studyIDs {
		sizes[id] = r.database.memtables.GetMemTableSize(id)
		records[id] = r.database.memtables.GetMemTableRecordCount(id)
	}
	return map[string]interface{}{
		"study_count": len(studyIDs),
		"sizes":       sizes,
		"records":     records,
	}
}
