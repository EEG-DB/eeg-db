package db

// ListStudies returns all study IDs.
func (db *DB) ListStudies() []string {
	return db.store.List()
}
