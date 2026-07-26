package meta

import (
	"context"
	"database/sql"
	"fmt"
)

const schemaVersion = 1

const currentSchema = `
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

CREATE TABLE IF NOT EXISTS pending_gc (
    file_path   TEXT PRIMARY KEY NOT NULL,
    deleted_at  TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_pending_gc_deleted_at ON pending_gc(deleted_at);

CREATE TABLE IF NOT EXISTS study_events (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    event_id     TEXT NOT NULL DEFAULT '',
    study_id     TEXT NOT NULL,
    event_type   TEXT NOT NULL DEFAULT '',
    onset_us     INTEGER NOT NULL,
    channel_id   INTEGER NOT NULL,
    code         TEXT NOT NULL,
    duration_us  INTEGER NOT NULL DEFAULT 0,
    description  TEXT NOT NULL DEFAULT '',
    trial_id     TEXT NOT NULL DEFAULT '',
    source       TEXT NOT NULL DEFAULT '',
    confidence   REAL NOT NULL DEFAULT 0,
    attributes_json TEXT NOT NULL DEFAULT '{}'
);

CREATE INDEX IF NOT EXISTS idx_study_events_study_onset ON study_events(study_id, onset_us);
CREATE INDEX IF NOT EXISTS idx_study_events_study_code ON study_events(study_id, code);
CREATE INDEX IF NOT EXISTS idx_study_events_study_type ON study_events(study_id, event_type, onset_us);
CREATE INDEX IF NOT EXISTS idx_study_events_study_trial ON study_events(study_id, trial_id, onset_us);

CREATE TABLE IF NOT EXISTS api_tokens (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    token_hash  TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL UNIQUE,
    role        TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    revoked_at  TEXT
);

CREATE INDEX IF NOT EXISTS idx_api_tokens_active ON api_tokens(revoked_at);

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

func migrate(ctx context.Context, db *sql.DB) error {
	var userVersion int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&userVersion); err != nil {
		return fmt.Errorf("read user_version: %w", err)
	}

	if userVersion == schemaVersion {
		return nil
	}
	if userVersion != 0 {
		return fmt.Errorf("unsupported metadata schema version %d; expected %d", userVersion, schemaVersion)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin schema initialization: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, currentSchema); err != nil {
		return fmt.Errorf("initialize metadata schema: %w", err)
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
		return fmt.Errorf("set metadata schema version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit metadata schema: %w", err)
	}
	return nil
}
