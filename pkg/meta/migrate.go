package meta

import (
	"database/sql"
	"fmt"
)

const schemaVersion = 6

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

const schemaV5 = `
CREATE TABLE IF NOT EXISTS quality_annotations (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    study_id           TEXT NOT NULL,
    channel_id         INTEGER,
    start_index        INTEGER NOT NULL DEFAULT 0,
    end_index          INTEGER NOT NULL DEFAULT 0,
    start_time_us      INTEGER NOT NULL DEFAULT 0,
    end_time_us        INTEGER NOT NULL DEFAULT 0,
    type               TEXT NOT NULL,
    severity           TEXT NOT NULL,
    confidence         REAL NOT NULL DEFAULT 1.0,
    source             TEXT NOT NULL,
    algorithm          TEXT NOT NULL DEFAULT '',
    algorithm_version  TEXT NOT NULL DEFAULT '',
    metrics_json       TEXT NOT NULL DEFAULT '{}',
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL,
    reviewed_by        TEXT NOT NULL DEFAULT '',
    review_note        TEXT NOT NULL DEFAULT '',
    FOREIGN KEY(study_id) REFERENCES studies(study_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_quality_annotations_study_range
    ON quality_annotations(study_id, start_index, end_index);
CREATE INDEX IF NOT EXISTS idx_quality_annotations_channel_range
    ON quality_annotations(study_id, channel_id, start_index, end_index);
CREATE INDEX IF NOT EXISTS idx_quality_annotations_type
    ON quality_annotations(study_id, type, severity, source);

CREATE TABLE IF NOT EXISTS quality_summaries (
    study_id                  TEXT NOT NULL,
    channel_id                INTEGER NOT NULL DEFAULT -1,
    annotation_count          INTEGER NOT NULL DEFAULT 0,
    bad_count                 INTEGER NOT NULL DEFAULT 0,
    unusable_count            INTEGER NOT NULL DEFAULT 0,
    bad_sample_count          INTEGER NOT NULL DEFAULT 0,
    unusable_sample_count     INTEGER NOT NULL DEFAULT 0,
    worst_severity            TEXT NOT NULL DEFAULT '',
    last_quality_scan_at      TEXT NOT NULL DEFAULT '',
    algorithm                 TEXT NOT NULL DEFAULT '',
    algorithm_version         TEXT NOT NULL DEFAULT '',
    updated_at                TEXT NOT NULL,
    PRIMARY KEY(study_id, channel_id),
    FOREIGN KEY(study_id) REFERENCES studies(study_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_quality_summaries_study
    ON quality_summaries(study_id);
`

const schemaV6 = `
ALTER TABLE study_events ADD COLUMN event_id TEXT NOT NULL DEFAULT '';
ALTER TABLE study_events ADD COLUMN event_type TEXT NOT NULL DEFAULT '';
ALTER TABLE study_events ADD COLUMN trial_id TEXT NOT NULL DEFAULT '';
ALTER TABLE study_events ADD COLUMN source TEXT NOT NULL DEFAULT '';
ALTER TABLE study_events ADD COLUMN confidence REAL NOT NULL DEFAULT 0;
ALTER TABLE study_events ADD COLUMN attributes_json TEXT NOT NULL DEFAULT '{}';

CREATE INDEX IF NOT EXISTS idx_study_events_study_type ON study_events(study_id, event_type, onset_us);
CREATE INDEX IF NOT EXISTS idx_study_events_study_trial ON study_events(study_id, trial_id, onset_us);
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
		userVersion = 4
	}

	if userVersion == 4 {
		if _, err := db.Exec(schemaV5); err != nil {
			return fmt.Errorf("apply schema v5: %w", err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version) VALUES (5)`); err != nil {
			return fmt.Errorf("record migration v5: %w", err)
		}
		if _, err := db.Exec(`PRAGMA user_version = 5`); err != nil {
			return fmt.Errorf("set user_version: %w", err)
		}
		userVersion = 5
	}

	if userVersion == 5 {
		if _, err := db.Exec(schemaV6); err != nil {
			return fmt.Errorf("apply schema v6: %w", err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version) VALUES (6)`); err != nil {
			return fmt.Errorf("record migration v6: %w", err)
		}
		if _, err := db.Exec(`PRAGMA user_version = 6`); err != nil {
			return fmt.Errorf("set user_version: %w", err)
		}
	}

	return nil
}
