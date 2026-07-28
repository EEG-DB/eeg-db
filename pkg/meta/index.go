package meta

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/errdefs"
	"github.com/eegdb/eegdb/pkg/logging"
)

var indexLog = logging.L("meta.index")

// Index provides inverted index for Study attributes backed by SQLite.
type Index struct {
	db *sql.DB
}

// NewIndex creates a new attribute index using the given SQLite database.
func NewIndex(db *sql.DB) *Index {
	return &Index{db: db}
}

// IndexStudy adds or updates a study in the index.
func (idx *Index) IndexStudy(ctx context.Context, study *domain.Study) {
	tx, err := idx.db.BeginTx(ctx, nil)
	if err != nil {
		indexLog.Error("index study failed: begin tx", "study_id", study.StudyID, "err", err)
		return
	}
	if err := idx.indexStudyTx(ctx, tx, study); err != nil {
		tx.Rollback()
		indexLog.Error("index study failed", "study_id", study.StudyID, "err", err)
		return
	}
	if err := tx.Commit(); err != nil {
		indexLog.Error("index study failed: commit", "study_id", study.StudyID, "err", err)
		return
	}
	indexLog.Debug("study indexed", "study_id", study.StudyID, "attrs", len(study.Attributes.ToMap()))
}

// RemoveStudy removes a study from the index.
func (idx *Index) RemoveStudy(ctx context.Context, studyID string) {
	tx, err := idx.db.BeginTx(ctx, nil)
	if err != nil {
		indexLog.Error("remove study from index failed: begin tx", "study_id", studyID, "err", err)
		return
	}
	if err := idx.removeStudyTx(ctx, tx, studyID); err != nil {
		tx.Rollback()
		indexLog.Error("remove study from index failed", "study_id", studyID, "err", err)
		return
	}
	if err := tx.Commit(); err != nil {
		indexLog.Error("remove study from index failed: commit", "study_id", studyID, "err", err)
		return
	}
	indexLog.Debug("study removed from index", "study_id", studyID)
}

// FindStudies returns study IDs matching ALL given attributes (AND semantics).
func (idx *Index) FindStudies(ctx context.Context, attrs map[string]string) ([]string, error) {
	if len(attrs) == 0 {
		return nil, nil
	}

	query, args := buildFindStudiesQuery(attrs)
	rows, err := idx.db.QueryContext(ctx, query, args...)
	if err != nil {
		indexLog.Error("find studies failed", "err", err)
		return nil, fmt.Errorf("find studies: %w", err)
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
	sort.Strings(ids)
	if len(ids) == 0 {
		return nil, rows.Err()
	}
	return ids, rows.Err()
}

// FindStudiesByAttr finds studies by a single attribute.
func (idx *Index) FindStudiesByAttr(ctx context.Context, key, value string) ([]string, error) {
	return idx.FindStudies(ctx, map[string]string{key: value})
}

// GetStudyAttrs returns the indexed attributes for a study.
func (idx *Index) GetStudyAttrs(ctx context.Context, studyID string) (map[string]string, bool) {
	rows, err := idx.db.QueryContext(ctx,
		`SELECT attr_key, attr_value FROM study_attrs WHERE study_id = ?`,
		studyID,
	)
	if err != nil {
		return nil, false
	}
	defer rows.Close()

	attrs := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, false
		}
		attrs[k] = v
	}
	if len(attrs) == 0 {
		return nil, false
	}

	copy := make(map[string]string, len(attrs))
	for k, v := range attrs {
		copy[k] = v
	}
	return copy, true
}

// Rebuild rebuilds the index from a list of studies.
func (idx *Index) Rebuild(ctx context.Context, studies []*domain.Study) {
	tx, err := idx.db.BeginTx(ctx, nil)
	if err != nil {
		indexLog.Error("rebuild index failed: begin tx", "err", err)
		return
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM study_attrs`); err != nil {
		tx.Rollback()
		indexLog.Error("rebuild index failed: clear attrs", "err", err)
		return
	}

	for _, study := range studies {
		if err := insertStudyAttrsTx(ctx, tx, study.StudyID, study.Attributes.ToMap()); err != nil {
			tx.Rollback()
			indexLog.Error("rebuild index failed for study", "study_id", study.StudyID, "err", err)
			return
		}
	}

	if err := tx.Commit(); err != nil {
		indexLog.Error("rebuild index failed: commit", "err", err)
		return
	}

	indexLog.Info("index rebuilt", "study_count", len(studies))
}

// Stats returns index statistics.
func (idx *Index) Stats(ctx context.Context) (map[string]interface{}, error) {
	var numStudies int
	if err := idx.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT study_id) FROM study_attrs`).Scan(&numStudies); err != nil {
		return nil, fmt.Errorf("count indexed studies: %w", err)
	}

	var numPostings int
	if err := idx.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM (SELECT DISTINCT attr_key, attr_value FROM study_attrs)`,
	).Scan(&numPostings); err != nil {
		return nil, fmt.Errorf("count index postings: %w", err)
	}

	return map[string]interface{}{
		"num_studies":  numStudies,
		"num_postings": numPostings,
	}, nil
}

func (idx *Index) indexStudyTx(ctx context.Context, tx *sql.Tx, study *domain.Study) error {
	if err := deleteStudyAttrsTx(ctx, tx, study.StudyID); err != nil {
		return err
	}
	return insertStudyAttrsTx(ctx, tx, study.StudyID, study.Attributes.ToMap())
}

func (idx *Index) removeStudyTx(ctx context.Context, tx *sql.Tx, studyID string) error {
	return deleteStudyAttrsTx(ctx, tx, studyID)
}

func insertStudyAttrsTx(ctx context.Context, tx *sql.Tx, studyID string, attrs map[string]string) error {
	for k, v := range attrs {
		if err := ValidateAttrKey(k); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO study_attrs(study_id, attr_key, attr_value) VALUES (?, ?, ?)`,
			studyID, k, v,
		); err != nil {
			return fmt.Errorf("insert attr %s=%s: %w", k, v, err)
		}
	}
	return nil
}

func deleteStudyAttrsTx(ctx context.Context, tx *sql.Tx, studyID string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM study_attrs WHERE study_id = ?`, studyID)
	if err != nil {
		return fmt.Errorf("delete attrs for %s: %w", studyID, err)
	}
	return nil
}

func buildFindStudiesQuery(attrs map[string]string) (string, []any) {
	n := len(attrs)
	parts := make([]string, 0, n)
	args := make([]any, 0, n*2+1)

	for k, v := range attrs {
		parts = append(parts, `(attr_key = ? AND attr_value = ?)`)
		args = append(args, k, v)
	}

	query := fmt.Sprintf(`
SELECT study_id
FROM study_attrs
WHERE %s
GROUP BY study_id
HAVING COUNT(*) = ?`, strings.Join(parts, " OR "))
	args = append(args, n)
	return query, args
}

func ValidateAttrKey(key string) error {
	if key == "" {
		return errdefs.InvalidArgument("attribute key cannot be empty")
	}
	if strings.Contains(key, "=") {
		return errdefs.InvalidArgument("attribute key cannot contain '='")
	}
	return nil
}
