package meta

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/eegdb/eegdb/pkg/common"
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
func (idx *Index) IndexStudy(study *common.Study) {
	tx, err := idx.db.Begin()
	if err != nil {
		indexLog.Error("index study failed: begin tx", "study_id", study.StudyID, "err", err)
		return
	}
	if err := idx.indexStudyTx(tx, study); err != nil {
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
func (idx *Index) RemoveStudy(studyID string) {
	tx, err := idx.db.Begin()
	if err != nil {
		indexLog.Error("remove study from index failed: begin tx", "study_id", studyID, "err", err)
		return
	}
	if err := idx.removeStudyTx(tx, studyID); err != nil {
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
func (idx *Index) FindStudies(attrs map[string]string) []string {
	if len(attrs) == 0 {
		return nil
	}

	query, args := buildFindStudiesQuery(attrs)
	rows, err := idx.db.Query(query, args...)
	if err != nil {
		indexLog.Error("find studies failed", "err", err)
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
	sort.Strings(ids)
	if len(ids) == 0 {
		return nil
	}
	return ids
}

// FindStudiesByAttr finds studies by a single attribute.
func (idx *Index) FindStudiesByAttr(key, value string) []string {
	return idx.FindStudies(map[string]string{key: value})
}

// GetStudyAttrs returns the indexed attributes for a study.
func (idx *Index) GetStudyAttrs(studyID string) (map[string]string, bool) {
	rows, err := idx.db.Query(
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
func (idx *Index) Rebuild(studies []*common.Study) {
	tx, err := idx.db.Begin()
	if err != nil {
		indexLog.Error("rebuild index failed: begin tx", "err", err)
		return
	}

	if _, err := tx.Exec(`DELETE FROM study_attrs`); err != nil {
		tx.Rollback()
		indexLog.Error("rebuild index failed: clear attrs", "err", err)
		return
	}

	for _, study := range studies {
		if err := insertStudyAttrsTx(tx, study.StudyID, study.Attributes.ToMap()); err != nil {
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
func (idx *Index) Stats() map[string]interface{} {
	var numStudies int
	_ = idx.db.QueryRow(`SELECT COUNT(DISTINCT study_id) FROM study_attrs`).Scan(&numStudies)

	var numPostings int
	_ = idx.db.QueryRow(
		`SELECT COUNT(*) FROM (SELECT DISTINCT attr_key, attr_value FROM study_attrs)`,
	).Scan(&numPostings)

	return map[string]interface{}{
		"num_studies":  numStudies,
		"num_postings": numPostings,
	}
}

func (idx *Index) indexStudyTx(tx *sql.Tx, study *common.Study) error {
	if err := deleteStudyAttrsTx(tx, study.StudyID); err != nil {
		return err
	}
	return insertStudyAttrsTx(tx, study.StudyID, study.Attributes.ToMap())
}

func (idx *Index) removeStudyTx(tx *sql.Tx, studyID string) error {
	return deleteStudyAttrsTx(tx, studyID)
}

func insertStudyAttrsTx(tx *sql.Tx, studyID string, attrs map[string]string) error {
	for k, v := range attrs {
		if err := ValidateAttrKey(k); err != nil {
			return err
		}
		if _, err := tx.Exec(
			`INSERT INTO study_attrs(study_id, attr_key, attr_value) VALUES (?, ?, ?)`,
			studyID, k, v,
		); err != nil {
			return fmt.Errorf("insert attr %s=%s: %w", k, v, err)
		}
	}
	return nil
}

func deleteStudyAttrsTx(tx *sql.Tx, studyID string) error {
	_, err := tx.Exec(`DELETE FROM study_attrs WHERE study_id = ?`, studyID)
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
		return fmt.Errorf("attribute key cannot be empty")
	}
	if strings.Contains(key, "=") {
		return fmt.Errorf("attribute key cannot contain '='")
	}
	return nil
}
