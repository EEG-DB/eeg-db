package db

// Maintenance owns administrative operations that inspect or rewrite database
// storage. Keeping it separate prevents routine data access from depending on
// destructive or process-level capabilities.
type Maintenance struct {
	database *Database
}

// Maintenance returns the administrative service associated with this Database.
func (db *Database) Maintenance() *Maintenance {
	return db.maintenance
}
