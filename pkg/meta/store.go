package meta

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/errdefs"
	"github.com/eegdb/eegdb/pkg/logging"
)

var storeLog = logging.L("meta.store")

// Store manages Study persistence in SQLite (meta.db).
type Store struct {
	basePath string
	db       *sql.DB
	mu       sync.RWMutex
}

// NewStore creates a new study store at basePath/meta.db.
func NewStore(basePath string) (*Store, error) {
	storeLog.Debug("creating store", "base_path", basePath)
	if err := os.MkdirAll(basePath, 0755); err != nil {
		storeLog.Error("create store dir failed", "base_path", basePath, "err", err)
		return nil, fmt.Errorf("create store dir: %w", err)
	}

	db, err := openMetaDB(basePath)
	if err != nil {
		storeLog.Error("open meta db failed", "base_path", basePath, "err", err)
		return nil, err
	}

	s := &Store{basePath: basePath, db: db}

	count, err := studyCount(context.Background(), db)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("count studies: %w", err)
	}
	storeLog.Info("store loaded", "study_count", count)
	return s, nil
}

// Database returns the underlying SQLite handle for sharing with Index.
func (s *Store) Database() *sql.DB {
	return s.db
}

// Close releases the underlying SQLite handle.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Create creates a new study.
func (s *Store) Create(ctx context.Context, study *domain.Study) error {
	if study.StudyID == "" {
		return errdefs.InvalidArgument("study ID is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	exists, err := studyExists(ctx, tx, study.StudyID)
	if err != nil {
		return fmt.Errorf("check study exists: %w", err)
	}
	if exists {
		storeLog.Warn("create study failed: already exists", "study_id", study.StudyID)
		return errdefs.AlreadyExists("study", study.StudyID)
	}

	if err := insertStudyTx(ctx, tx, study); err != nil {
		storeLog.Error("save study failed", "study_id", study.StudyID, "err", err)
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit create: %w", err)
	}

	storeLog.Debug("study created in store", "study_id", study.StudyID)
	return nil
}

// Get retrieves a study by ID.
func (s *Store) Get(ctx context.Context, studyID string) (*domain.Study, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	study, err := loadStudy(ctx, s.db, studyID)
	if err != nil {
		if err == sql.ErrNoRows {
			storeLog.Debug("study not found", "study_id", studyID)
			return nil, errdefs.NotFound("study", studyID)
		}
		return nil, err
	}
	return study, nil
}

// Update updates an existing study.
func (s *Store) Update(ctx context.Context, study *domain.Study) error {
	if study.StudyID == "" {
		return errdefs.InvalidArgument("study ID is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if err := updateStudyTx(ctx, tx, study); err != nil {
		if err == errStudyNotFound {
			storeLog.Warn("update study failed: not found", "study_id", study.StudyID)
			return errdefs.NotFound("study", study.StudyID)
		}
		storeLog.Error("save study failed", "study_id", study.StudyID, "err", err)
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit update: %w", err)
	}

	storeLog.Debug("study updated in store", "study_id", study.StudyID)
	return nil
}

// UpdateCatalog updates only user-managed Study metadata. Event rows and
// physical SSTable references are intentionally outside this mutation.
func (s *Store) UpdateCatalog(ctx context.Context, study *domain.Study) error {
	if study.StudyID == "" {
		return errdefs.InvalidArgument("study ID is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin catalog update: %w", err)
	}
	defer tx.Rollback()
	if err := updateStudyBaseTx(ctx, tx, study); err != nil {
		if err == errStudyNotFound {
			return errdefs.NotFound("study", study.StudyID)
		}
		return err
	}
	if err := replaceStudyAttrsTx(ctx, tx, study.StudyID, study.Attributes.ToMap()); err != nil {
		return err
	}
	if err := replaceStudyChannelsTx(ctx, tx, study.StudyID, study.Channels); err != nil {
		return err
	}
	if err := replaceStudySourceFileTx(ctx, tx, study.StudyID, study.SourceFile); err != nil {
		return err
	}
	return tx.Commit()
}

// Delete removes a study and its dependent rows.
func (s *Store) Delete(ctx context.Context, studyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if err := deleteStudyTx(ctx, tx, studyID); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete: %w", err)
	}

	storeLog.Debug("study deleted from store", "study_id", studyID)
	return nil
}

// List returns all study IDs.
func (s *Store) List(ctx context.Context) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.QueryContext(ctx, `SELECT study_id FROM studies ORDER BY created_at, study_id`)
	if err != nil {
		return nil, fmt.Errorf("list studies: %w", err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan study ID: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate studies: %w", err)
	}
	return ids, nil
}

// AddSSTableRef adds an SSTable reference to a study.
func (s *Store) AddSSTableRef(ctx context.Context, studyID string, ref domain.SSTableRef) error {
	if ref.FilePath == "" {
		return fmt.Errorf("sstable file path is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	exists, err := studyExists(ctx, tx, studyID)
	if err != nil {
		return fmt.Errorf("check study exists: %w", err)
	}
	if !exists {
		return errdefs.NotFound("study", studyID)
	}

	createdAt := ref.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	tombstone := 0
	if ref.Tombstone {
		tombstone = 1
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT OR REPLACE INTO study_sstable_files(
			study_id, file_path, shard_id, start_index, end_index,
			num_blocks, data_size, level, remote_key, created_at, tombstone
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		studyID, ref.FilePath, ref.ShardID, ref.IndexRange.Start, ref.IndexRange.End,
		ref.NumBlocks, ref.DataSize, ref.Level, ref.RemoteKey,
		createdAt.UTC().Format(time.RFC3339Nano), tombstone,
	); err != nil {
		return fmt.Errorf("insert sstable ref: %w", err)
	}
	if err := touchStudyTx(ctx, tx, studyID); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit add sstable ref: %w", err)
	}
	return nil
}

// GetAll returns a copy of all studies.
func (s *Store) GetAll(ctx context.Context) ([]*domain.Study, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.QueryContext(ctx, `SELECT study_id FROM studies ORDER BY created_at, study_id`)
	if err != nil {
		return nil, fmt.Errorf("list studies: %w", err)
	}
	defer rows.Close()

	var result []*domain.Study
	for rows.Next() {
		var studyID string
		if err := rows.Scan(&studyID); err != nil {
			return nil, fmt.Errorf("scan study ID: %w", err)
		}
		study, err := loadStudy(ctx, s.db, studyID)
		if err != nil {
			return nil, fmt.Errorf("load study %s: %w", studyID, err)
		}
		result = append(result, study)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate studies: %w", err)
	}
	return result, nil
}

// Count returns number of studies.
func (s *Store) Count(ctx context.Context) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	count, err := studyCount(ctx, s.db)
	if err != nil {
		return 0, fmt.Errorf("count studies: %w", err)
	}
	return count, nil
}
