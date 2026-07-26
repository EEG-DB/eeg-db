package db

import "context"

// ListStudies returns all study IDs.
func (db *DB) ListStudies(ctx context.Context) []string {
	return db.store.List(ctx)
}
