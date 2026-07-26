package meta

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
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

	count, err := studyCount(db)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("count studies: %w", err)
	}
	storeLog.Info("store loaded", "study_count", count)
	return s, nil
}

// DB returns the underlying SQLite handle for sharing with Index.
func (s *Store) DB() *sql.DB {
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
func (s *Store) Create(study *common.Study) error {
	if study.StudyID == "" {
		return fmt.Errorf("study ID is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRow(`SELECT 1 FROM studies WHERE study_id = ?`, study.StudyID).Scan(&exists); err == nil {
		storeLog.Warn("create study failed: already exists", "study_id", study.StudyID)
		return fmt.Errorf("study %s already exists", study.StudyID)
	} else if err != sql.ErrNoRows {
		return fmt.Errorf("check study exists: %w", err)
	}

	if err := insertStudyTx(tx, study); err != nil {
		storeLog.Error("save study failed", "study_id", study.StudyID, "err", err)
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit create: %w", err)
	}

	storeLog.Debug("study created in store", "study_id", study.StudyID)
	return nil
}

// CreateWithIndex creates a study and indexes its attributes atomically.
func (s *Store) CreateWithIndex(study *common.Study, idx *Index) error {
	if study.StudyID == "" {
		return fmt.Errorf("study ID is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRow(`SELECT 1 FROM studies WHERE study_id = ?`, study.StudyID).Scan(&exists); err == nil {
		storeLog.Warn("create study failed: already exists", "study_id", study.StudyID)
		return fmt.Errorf("study %s already exists", study.StudyID)
	} else if err != sql.ErrNoRows {
		return fmt.Errorf("check study exists: %w", err)
	}

	if err := insertStudyTx(tx, study); err != nil {
		return err
	}
	if err := idx.indexStudyTx(tx, study); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit create: %w", err)
	}

	storeLog.Debug("study created in store", "study_id", study.StudyID)
	return nil
}

// Get retrieves a study by ID.
func (s *Store) Get(studyID string) (*common.Study, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	study, err := loadStudy(s.db, studyID)
	if err != nil {
		if err == sql.ErrNoRows {
			storeLog.Debug("study not found", "study_id", studyID)
			return nil, fmt.Errorf("study %s not found", studyID)
		}
		return nil, err
	}
	return study, nil
}

// Update updates an existing study (payload only; does not update attribute index).
func (s *Store) Update(study *common.Study) error {
	if study.StudyID == "" {
		return fmt.Errorf("study ID is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if err := updateStudyTx(tx, study); err != nil {
		if err == errStudyNotFound {
			storeLog.Warn("update study failed: not found", "study_id", study.StudyID)
			return fmt.Errorf("study %s not found", study.StudyID)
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

// UpdateWithIndex updates a study and its attribute index atomically.
func (s *Store) UpdateWithIndex(study *common.Study, idx *Index) error {
	if study.StudyID == "" {
		return fmt.Errorf("study ID is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if err := updateStudyTx(tx, study); err != nil {
		if err == errStudyNotFound {
			storeLog.Warn("update study failed: not found", "study_id", study.StudyID)
			return fmt.Errorf("study %s not found", study.StudyID)
		}
		return err
	}
	if err := idx.indexStudyTx(tx, study); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit update: %w", err)
	}

	storeLog.Debug("study updated in store", "study_id", study.StudyID)
	return nil
}

// Delete removes a study and its attribute rows.
func (s *Store) Delete(studyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if err := deleteStudyTx(tx, studyID); err != nil {
		return err
	}
	if err := deleteStudyAttrsTx(tx, studyID); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete: %w", err)
	}

	storeLog.Debug("study deleted from store", "study_id", studyID)
	return nil
}

// DeleteWithIndex removes a study and its index entries atomically.
func (s *Store) DeleteWithIndex(studyID string, idx *Index) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if err := deleteStudyTx(tx, studyID); err != nil {
		return err
	}
	if err := idx.removeStudyTx(tx, studyID); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete: %w", err)
	}

	storeLog.Debug("study deleted from store", "study_id", studyID)
	return nil
}

// List returns all study IDs.
func (s *Store) List() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT study_id FROM studies`)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return ids
		}
		ids = append(ids, id)
	}
	return ids
}

// AddSSTableRef adds an SSTable reference to a study.
func (s *Store) AddSSTableRef(studyID string, ref common.SSTableRef) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	study, err := loadStudy(s.db, studyID)
	if err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("study %s not found", studyID)
		}
		return err
	}

	study.SSTableFiles = append(study.SSTableFiles, ref)
	return updateStudyPayload(s.db, study)
}

// GetAll returns a copy of all studies.
func (s *Store) GetAll() []*common.Study {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT payload FROM studies`)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var result []*common.Study
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			continue
		}
		study, err := decodeStudy(payload)
		if err != nil {
			continue
		}
		result = append(result, study)
	}
	return result
}

// Count returns number of studies.
func (s *Store) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()

	count, err := studyCount(s.db)
	if err != nil {
		return 0
	}
	return count
}

var errStudyNotFound = fmt.Errorf("study not found")

func insertStudyTx(tx *sql.Tx, study *common.Study) error {
	payload, err := encodeStudy(study)
	if err != nil {
		return err
	}
	createdAt := study.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	_, err = tx.Exec(
		`INSERT INTO studies(study_id, payload, created_at, updated_at) VALUES (?, ?, ?, datetime('now'))`,
		study.StudyID, payload, createdAt.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("insert study: %w", err)
	}
	return nil
}

func updateStudyTx(tx *sql.Tx, study *common.Study) error {
	payload, err := encodeStudy(study)
	if err != nil {
		return err
	}
	res, err := tx.Exec(
		`UPDATE studies SET payload = ?, updated_at = datetime('now') WHERE study_id = ?`,
		payload, study.StudyID,
	)
	if err != nil {
		return fmt.Errorf("update study: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}
	if n == 0 {
		return errStudyNotFound
	}
	return nil
}

func deleteStudyTx(tx *sql.Tx, studyID string) error {
	res, err := tx.Exec(`DELETE FROM studies WHERE study_id = ?`, studyID)
	if err != nil {
		return fmt.Errorf("delete study: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil // idempotent: deleting a missing study is not an error
	}
	return nil
}

func updateStudyPayload(db sqlExecutor, study *common.Study) error {
	payload, err := encodeStudy(study)
	if err != nil {
		return err
	}
	res, err := db.Exec(
		`UPDATE studies SET payload = ?, updated_at = datetime('now') WHERE study_id = ?`,
		payload, study.StudyID,
	)
	if err != nil {
		return fmt.Errorf("update study: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("study %s not found", study.StudyID)
	}
	return nil
}

func loadStudy(db sqlExecutor, studyID string) (*common.Study, error) {
	var payload []byte
	err := db.QueryRow(`SELECT payload FROM studies WHERE study_id = ?`, studyID).Scan(&payload)
	if err != nil {
		return nil, err
	}
	return decodeStudy(payload)
}

func encodeStudy(study *common.Study) ([]byte, error) {
	data, err := json.Marshal(study)
	if err != nil {
		return nil, fmt.Errorf("marshal study: %w", err)
	}
	return data, nil
}

func decodeStudy(payload []byte) (*common.Study, error) {
	var study common.Study
	if err := json.Unmarshal(payload, &study); err != nil {
		return nil, fmt.Errorf("unmarshal study: %w", err)
	}
	copy := study
	return &copy, nil
}

type sqlExecutor interface {
	Exec(query string, args ...any) (sql.Result, error)
	QueryRow(query string, args ...any) *sql.Row
}
