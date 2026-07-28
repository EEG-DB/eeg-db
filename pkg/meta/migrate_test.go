package meta

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMigrateCreatesSchema(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "meta.db")

	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	defer db.Close()

	require.NoError(t, migrate(context.Background(), db))

	var version int
	require.NoError(t, db.QueryRow(`PRAGMA user_version`).Scan(&version))
	assert.Equal(t, schemaVersion, version)

	var tableCount int
	require.NoError(t, db.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN (
			'studies','study_attrs','study_channels','study_sstable_files','study_source_files',
			'meta_kv','pending_gc','study_events','api_tokens','quality_annotations','quality_summaries'
		)`,
	).Scan(&tableCount))
	assert.Equal(t, 11, tableCount)

	var studyColumnCount int
	require.NoError(t, db.QueryRow(
		`SELECT COUNT(*) FROM pragma_table_info('studies')
		 WHERE name IN (
			'study_id','name','created_at','updated_at','start_index','end_index',
			'num_samples','subject_id','patient_id','data_record_dur_sec',
			'record_start_time','source_file_format','source_format_warning','deletion_state'
		)`,
	).Scan(&studyColumnCount))
	assert.Equal(t, 14, studyColumnCount)

	var payloadColumnCount int
	require.NoError(t, db.QueryRow(
		`SELECT COUNT(*) FROM pragma_table_info('studies') WHERE name = 'payload'`,
	).Scan(&payloadColumnCount))
	assert.Equal(t, 0, payloadColumnCount)

	var eventColumnCount int
	require.NoError(t, db.QueryRow(
		`SELECT COUNT(*) FROM pragma_table_info('study_events')
		 WHERE name IN ('event_id','event_type','trial_id','source','confidence','attributes_json')`,
	).Scan(&eventColumnCount))
	assert.Equal(t, 6, eventColumnCount)

	require.NoError(t, migrate(context.Background(), db))
}

func TestMigrateRejectsUnknownSchemaVersion(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "meta.db"))
	require.NoError(t, err)
	defer db.Close()

	_, err = db.Exec(`PRAGMA user_version = 99`)
	require.NoError(t, err)

	err = migrate(context.Background(), db)
	require.ErrorContains(t, err, "unsupported metadata schema version 99")
}

func TestMigrateAddsDeletionStateToVersionTwo(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "meta.db"))
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE studies (study_id TEXT PRIMARY KEY); PRAGMA user_version = 2`)
	require.NoError(t, err)

	require.NoError(t, migrate(context.Background(), db))

	var columns int
	require.NoError(t, db.QueryRow(
		`SELECT COUNT(*) FROM pragma_table_info('studies') WHERE name = 'deletion_state'`,
	).Scan(&columns))
	assert.Equal(t, 1, columns)
}

func TestNewStoreRunsMigrate(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	_, err := os.Stat(filepath.Join(dir, "meta.db"))
	require.NoError(t, err)
	count, err := store.Count(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, count)
}
