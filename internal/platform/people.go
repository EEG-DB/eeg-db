package platform

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	storage "github.com/EEG-DB/eegdb-storage"
)

func initPeople(db *sql.DB) error {
	_, err := db.Exec(`
CREATE TABLE IF NOT EXISTS registry_key (id INTEGER PRIMARY KEY CHECK(id=1),secret BLOB NOT NULL);
INSERT OR IGNORE INTO registry_key VALUES(1,randomblob(32));
CREATE TABLE IF NOT EXISTS persons (id TEXT PRIMARY KEY, hint BLOB);
CREATE INDEX IF NOT EXISTS person_hint ON persons(hint);
CREATE TABLE IF NOT EXISTS identifiers (digest BLOB PRIMARY KEY, person TEXT NOT NULL REFERENCES persons(id));
CREATE TABLE IF NOT EXISTS assignments (
 scope TEXT NOT NULL, study TEXT NOT NULL, person TEXT NOT NULL REFERENCES persons(id),
 operator TEXT NOT NULL,created TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, PRIMARY KEY(scope,study));
CREATE TABLE IF NOT EXISTS person_edges (
 edge TEXT PRIMARY KEY, member TEXT NOT NULL REFERENCES persons(id),parent TEXT NOT NULL REFERENCES persons(id),
 reason TEXT NOT NULL, operator TEXT NOT NULL, created TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
 undone_by TEXT, undone TEXT);
CREATE UNIQUE INDEX IF NOT EXISTS active_parent ON person_edges(member) WHERE undone IS NULL;
CREATE TABLE IF NOT EXISTS rejected_pairs(a TEXT,b TEXT,operator TEXT NOT NULL, PRIMARY KEY(a,b));
CREATE TABLE IF NOT EXISTS removed_assignments (
 scope TEXT NOT NULL, study TEXT NOT NULL, person TEXT NOT NULL,
 linked_by TEXT NOT NULL, linked_at TEXT NOT NULL,
 removed_by TEXT NOT NULL, reason TEXT NOT NULL, removed_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);
`)
	return err
}

type Identifier struct {
	Issuer string `json:"issuer"`
	Value  string `json:"identifier"`
	// Hint is optional evidence, never sufficient for an automatic match.
	Hint string `json:"match_hint,omitempty"`
}
type PersonLink struct {
	StudyID    string   `json:"study_id"`
	PersonID   string   `json:"person_id,omitempty"`
	State      string   `json:"state"`
	Candidates []string `json:"candidates,omitempty"`
}
type Resolution struct {
	Person string `json:"person_id"`
	Other  string `json:"other_id"`
	Reason string `json:"reason"`
}
type Merge struct {
	ID string `json:"merge_id"`
	Resolution
	Operator string `json:"operator"`
	Created  string `json:"created"`
	UndoneBy string `json:"undone_by,omitempty"`
	Undone   string `json:"undone,omitempty"`
}

func tag(secret []byte, parts ...string) []byte {
	mac := hmac.New(sha256.New, secret)
	// Length-delimit the issuer and value, even when they contain separators.
	_ = json.NewEncoder(mac).Encode(parts)
	return mac.Sum(nil)
}

// LinkStudy accepts only verified issuer-scoped identifiers. No raw identifiers
// or matching hints are persisted in the platform registry.
func LinkStudy(ctx context.Context, db *sql.DB, scope, study, operator string, id Identifier) (PersonLink, error) {
	id.Issuer = strings.TrimSpace(id.Issuer)
	id.Value = strings.TrimSpace(id.Value)
	id.Hint = strings.TrimSpace(id.Hint)
	if id.Issuer == "" || id.Value == "" || len(id.Issuer) > 128 || len(id.Value) > 512 || len(id.Hint) > 512 {
		return PersonLink{}, storage.InvalidArgument("a trusted issuer and identifier are required (128/512 bytes; hint up to 512 bytes)")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return PersonLink{}, err
	}
	defer tx.Rollback()
	var key []byte
	if err := tx.QueryRowContext(ctx, "SELECT secret FROM registry_key WHERE id=1").Scan(&key); err != nil {
		return PersonLink{}, err
	}
	digest := tag(key, "id", id.Issuer, id.Value)
	var person string
	err = tx.QueryRowContext(ctx, "SELECT person FROM identifiers WHERE digest=?", digest).Scan(&person)
	if errors.Is(err, sql.ErrNoRows) {
		person = rand.Text()
		var hint []byte
		if id.Hint != "" {
			hint = tag(key, "hint", id.Hint)
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO persons VALUES(?,?)", person, hint); err != nil {
			return PersonLink{}, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO identifiers VALUES(?,?)", digest, person); err != nil {
			return PersonLink{}, err
		}
	} else if err != nil {
		return PersonLink{}, err
	}
	// Persist the original assignment, even if the identifier belongs to a
	// merged person. Undoing a merge therefore restores all source memberships.
	if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO assignments(scope,study,person,operator) VALUES(?,?,?,?)", scope, study, person, operator); err != nil {
		return PersonLink{}, err
	}
	var prior string
	if err = tx.QueryRowContext(ctx, "SELECT person FROM assignments WHERE scope=? AND study=?", scope, study).Scan(&prior); err != nil {
		return PersonLink{}, err
	}
	if prior != person {
		return PersonLink{}, storage.Conflict("recording already linked to another identifier")
	}
	result, err := personLink(ctx, tx, scope, study)
	if err != nil {
		return PersonLink{}, err
	}
	return result, tx.Commit()
}

func LookupPerson(ctx context.Context, db *sql.DB, scope, study string) (PersonLink, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return PersonLink{}, err
	}
	defer tx.Rollback()
	return personLink(ctx, tx, scope, study)
}

// UnlinkStudy archives the original assignment before returning the recording
// to the unassigned pool. Existing snapshots keep the original grouping.
func UnlinkStudy(ctx context.Context, db *sql.DB, scope, study, expected, operator, reason string) (PersonLink, error) {
	if expected == "" || strings.TrimSpace(reason) == "" || len(reason) > 512 {
		return PersonLink{}, storage.InvalidArgument("current person_id and correction reason required")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return PersonLink{}, err
	}
	defer tx.Rollback()
	link, err := personLink(ctx, tx, scope, study)
	if err != nil {
		return PersonLink{}, err
	}
	if link.PersonID != expected {
		return PersonLink{}, storage.Conflict("refresh the current person assignment before correcting it")
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO removed_assignments(scope,study,person,linked_by,linked_at,removed_by,reason)
	 SELECT scope,study,person,operator,created,?,? FROM assignments WHERE scope=? AND study=?`,
		operator, reason, scope, study)
	if err != nil {
		return PersonLink{}, err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM assignments WHERE scope=? AND study=?", scope, study); err != nil {
		return PersonLink{}, err
	}
	return PersonLink{StudyID: study, State: "unassigned"}, tx.Commit()
}

// Relations form a forest. Only a root may be merged with another root.
// Resolve at read time so a correction never rewrites existing assignments.
const rootsSQL = `
WITH RECURSIVE chain(id) AS (
 SELECT id FROM persons WHERE id=?
 UNION SELECT parent FROM person_edges JOIN chain ON member=id WHERE undone IS NULL
)
SELECT id FROM chain WHERE NOT EXISTS (SELECT 1 FROM person_edges WHERE member=id AND undone IS NULL)`

func rootID(ctx context.Context, tx *sql.Tx, id string) (string, error) {
	var root string
	err := tx.QueryRowContext(ctx, rootsSQL, id).Scan(&root)
	if errors.Is(err, sql.ErrNoRows) {
		return "", storage.NotFound("person", id)
	}
	return root, err
}

func personLink(ctx context.Context, tx *sql.Tx, scope, study string) (PersonLink, error) {
	result := PersonLink{StudyID: study, State: "unassigned"}
	var person string
	err := tx.QueryRowContext(ctx, "SELECT person FROM assignments WHERE scope=? AND study=?", scope, study).Scan(&person)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	root, err := rootID(ctx, tx, person)
	if err != nil {
		return result, err
	}
	result.PersonID = root
	result.State = "linked"
	rows, err := tx.QueryContext(ctx, `
 WITH RECURSIVE family(id) AS (
  SELECT ? UNION SELECT member FROM person_edges JOIN family ON parent=id WHERE undone IS NULL
 ), candidates(id) AS (
  SELECT id FROM persons WHERE hint IN (SELECT hint FROM persons JOIN family USING(id) WHERE hint IS NOT NULL)
  UNION SELECT parent FROM person_edges JOIN candidates ON member=id WHERE undone IS NULL
 )
 SELECT id FROM candidates WHERE id!=?
 AND NOT EXISTS(SELECT 1 FROM person_edges WHERE member=id AND undone IS NULL)
 AND NOT EXISTS(SELECT 1 FROM rejected_pairs WHERE a=min(id,?) AND b=max(id,?)) ORDER BY id`, root, root, root, root)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return result, err
		}
		result.Candidates = append(result.Candidates, id)
		result.State = "needs_review"
	}
	return result, rows.Err()
}

func ResolvePeople(ctx context.Context, db *sql.DB, operator string, res Resolution, merge bool) (string, error) {
	if res.Person == "" || res.Other == "" || res.Person == res.Other || strings.TrimSpace(res.Reason) == "" || len(res.Reason) > 512 {
		return "", storage.InvalidArgument("two different person IDs and a reason are required")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	for _, id := range []string{res.Person, res.Other} {
		root, err := rootID(ctx, tx, id)
		if err != nil {
			return "", err
		}
		if root != id {
			return "", storage.Conflict("refresh the person IDs before reviewing")
		}
	}
	a, b := min(res.Person, res.Other), max(res.Person, res.Other)
	if !merge {
		if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO rejected_pairs VALUES(?,?,?)", a, b, operator); err != nil {
			return "", err
		}
		return "", tx.Commit()
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM rejected_pairs WHERE a=? AND b=?", a, b); err != nil {
		return "", err
	}
	edge := rand.Text()
	if _, err = tx.ExecContext(ctx, "INSERT INTO person_edges(edge,parent,member,reason,operator) VALUES(?,?,?,?,?)", edge, res.Person, res.Other, res.Reason, operator); err != nil {
		return "", err
	}
	return edge, tx.Commit()
}

func UndoMerge(ctx context.Context, db *sql.DB, edge, operator string) error {
	result, err := db.ExecContext(ctx, "UPDATE person_edges SET undone=CURRENT_TIMESTAMP,undone_by=? WHERE edge=? AND undone IS NULL", operator, edge)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return storage.Conflict("merge is not active")
	}
	return nil
}

func PersonHistory(ctx context.Context, db *sql.DB, person string) ([]Merge, error) {
	rows, err := db.QueryContext(ctx, "SELECT edge,parent,member,reason,operator,created,coalesce(undone_by,''),coalesce(undone,'') FROM person_edges WHERE parent=? OR member=? ORDER BY rowid", person, person)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Merge{}
	for rows.Next() {
		var entry Merge
		if err := rows.Scan(&entry.ID, &entry.Person, &entry.Other, &entry.Reason, &entry.Operator, &entry.Created, &entry.UndoneBy, &entry.Undone); err != nil {
			return nil, err
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}
func PersonStudies(ctx context.Context, db *sql.DB, scope, id string) ([]string, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	root, err := rootID(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `WITH RECURSIVE family(id) AS (
  SELECT ? UNION SELECT member FROM person_edges JOIN family ON parent=id WHERE undone IS NULL
 ) SELECT study FROM assignments WHERE scope=? AND person IN (SELECT id FROM family) ORDER BY study`, root, scope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var study string
		if err := rows.Scan(&study); err != nil {
			return nil, err
		}
		ids = append(ids, study)
	}
	return ids, rows.Err()
}
