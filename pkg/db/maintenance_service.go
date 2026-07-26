package db

// Maintenance owns administrative operations that inspect or rewrite database
// storage. Keeping it separate prevents routine data access from depending on
// destructive or process-level capabilities.
type Maintenance struct {
	database *DB
}

// Maintenance returns the administrative service associated with this DB.
func (db *DB) Maintenance() *Maintenance {
	return db.maintenance
}
