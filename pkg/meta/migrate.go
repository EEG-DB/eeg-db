package meta

import (
	"database/sql"
	"fmt"
)

const schemaVersion = 4

const schemaV1 = `
CREATE TABLE IF NOT EXISTS schema_migrations (
    version     INTEGER PRIMARY KEY,
    applied_at  TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE IF NOT EXISTS studies (
    study_id    TEXT PRIMARY KEY NOT NULL,
    payload     BLOB NOT NULL,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE INDEX IF NOT EXISTS idx_studies_created_at ON studies(created_at);

CREATE TABLE IF NOT EXISTS study_attrs (
    study_id    TEXT NOT NULL,
    attr_key    TEXT NOT NULL,
    attr_value  TEXT NOT NULL,
    PRIMARY KEY (study_id, attr_key)
);

CREATE INDEX IF NOT EXISTS idx_study_attrs_kv ON study_attrs(attr_key, attr_value, study_id);

CREATE TABLE IF NOT EXISTS meta_kv (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
`

const schemaV2 = `
CREATE TABLE IF NOT EXISTS pending_gc (
    file_path   TEXT PRIMARY KEY NOT NULL,
    deleted_at  TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_pending_gc_deleted_at ON pending_gc(deleted_at);
`

const schemaV3 = `
CREATE TABLE IF NOT EXISTS study_events (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    study_id     TEXT NOT NULL,
    onset_us     INTEGER NOT NULL,
    channel_id   INTEGER NOT NULL,
    code         TEXT NOT NULL,
    duration_us  INTEGER NOT NULL DEFAULT 0,
    description  TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_study_events_study_onset ON study_events(study_id, onset_us);
CREATE INDEX IF NOT EXISTS idx_study_events_study_code ON study_events(study_id, code);
`

const schemaV4 = `
CREATE TABLE IF NOT EXISTS api_tokens (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    token_hash  TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL UNIQUE,
    role        TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    revoked_at  TEXT
);

CREATE INDEX IF NOT EXISTS idx_api_tokens_active ON api_tokens(revoked_at);
`

func migrate(db *sql.DB) error {
	var userVersion int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&userVersion); err != nil {
		return fmt.Errorf("read user_version: %w", err)
	}

	if userVersion >= schemaVersion {
		return nil
	}

	if userVersion == 0 {
		if _, err := db.Exec(schemaV1); err != nil {
			return fmt.Errorf("apply schema v1: %w", err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version) VALUES (1)`); err != nil {
			return fmt.Errorf("record migration v1: %w", err)
		}
		userVersion = 1
	}

	if userVersion == 1 {
		if _, err := db.Exec(schemaV2); err != nil {
			return fmt.Errorf("apply schema v2: %w", err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version) VALUES (2)`); err != nil {
			return fmt.Errorf("record migration v2: %w", err)
		}
		userVersion = 2
	}

	if userVersion == 2 {
		if _, err := db.Exec(schemaV3); err != nil {
			return fmt.Errorf("apply schema v3: %w", err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version) VALUES (3)`); err != nil {
			return fmt.Errorf("record migration v3: %w", err)
		}
		userVersion = 3
	}

	if userVersion == 3 {
		if _, err := db.Exec(schemaV4); err != nil {
			return fmt.Errorf("apply schema v4: %w", err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version) VALUES (4)`); err != nil {
			return fmt.Errorf("record migration v4: %w", err)
		}
		if _, err := db.Exec(`PRAGMA user_version = 4`); err != nil {
			return fmt.Errorf("set user_version: %w", err)
		}
	}

	return nil
}
