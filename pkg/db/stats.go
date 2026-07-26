package db

// ListStudies returns all study IDs.
func (db *DB) ListStudies() []string {
	return db.store.List()
}

// DataDir returns the database data directory.
func (db *DB) DataDir() string {
	return db.dataDir
}

// Stats returns database statistics.
func (db *DB) Stats() map[string]interface{} {
	return map[string]interface{}{
		"studies":       db.store.Count(),
		"index_stats":   db.index.Stats(),
		"storage_stats": db.StorageStats(),
		"data_dir":      db.dataDir,
	}
}

// StorageStats returns lightweight SSTable reference statistics from metadata.
func (db *DB) StorageStats() map[string]interface{} {
	referenced := 0
	tombstoned := 0
	remoteOnly := 0
	var bytes int64
	for _, study := range db.store.GetAll() {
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
func (db *DB) MemTableStats() map[string]interface{} {
	studyIDs := db.memtables.GetAllStudyIDs()
	sizes := make(map[string]int64)
	records := make(map[string]int64)
	for _, id := range studyIDs {
		sizes[id] = db.memtables.GetMemTableSize(id)
		records[id] = db.memtables.GetMemTableRecordCount(id)
	}
	return map[string]interface{}{
		"study_count": len(studyIDs),
		"sizes":       sizes,
		"records":     records,
	}
}
