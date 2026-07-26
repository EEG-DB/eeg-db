package db

// Events owns event persistence and derived trial queries.
type Events struct {
	database *DB
}

// Events returns the event service associated with this DB.
func (db *DB) Events() *Events {
	return db.events
}

// Quality owns quality annotations, scoring, and detector execution.
type Quality struct {
	database *DB
}

// Quality returns the quality service associated with this DB.
func (db *DB) Quality() *Quality {
	return db.quality
}

// Imports owns file ingestion and resumable import jobs.
type Imports struct {
	database *DB
}

// Imports returns the ingestion service associated with this DB.
func (db *DB) Imports() *Imports {
	return db.imports
}
