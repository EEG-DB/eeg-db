package db

// Events owns event persistence and derived trial queries.
type Events struct {
	database *Database
}

// Events returns the event service associated with this Database.
func (db *Database) Events() *Events {
	return db.events
}

// Quality owns quality annotations, scoring, and detector execution.
type Quality struct {
	database *Database
}

// Quality returns the quality service associated with this Database.
func (db *Database) Quality() *Quality {
	return db.quality
}

// Imports owns file ingestion and resumable import jobs.
type Imports struct {
	database *Database
}

// Imports returns the ingestion service associated with this Database.
func (db *Database) Imports() *Imports {
	return db.imports
}
