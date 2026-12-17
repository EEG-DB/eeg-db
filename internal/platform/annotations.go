package platform

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	domain "github.com/EEG-DB/eegdb-storage"
)

// AnnotationStore is scoped to one authenticated account and one recording.
// Labels are independent of acquisition events and detector-owned quality marks.
type AnnotationStore struct {
	DB                       *sql.DB
	Database, StudyID, Actor string
	Channels                 []domain.ChannelDef
}

// Label times are in microseconds relative to the recording origin.
// Equal endpoints represent a point. An omitted channel covers the study.
type Label struct {
	ID         string            `json:"label_id"`
	Label      string            `json:"label"`
	StartUS    *int64            `json:"start_us"`
	EndUS      *int64            `json:"end_us"`
	ChannelID  *uint16           `json:"channel_id,omitempty"`
	Confidence *float64          `json:"confidence,omitempty"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

type AnnotationVersion struct {
	SetID       string          `json:"set_id"`
	Revision    int64           `json:"revision"`
	Name        string          `json:"name"`
	Owner       string          `json:"owner"`
	CreatedAt   string          `json:"created_at"`
	PublishedAt string          `json:"published_at,omitempty"`
	Labels      json.RawMessage `json:"labels,omitempty"`
}

func InitAnnotations(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS annotation_versions (
        database_id TEXT NOT NULL, study_id TEXT NOT NULL, set_id TEXT NOT NULL,
        revision INTEGER NOT NULL CHECK(revision > 0), name TEXT NOT NULL, owner TEXT NOT NULL,
        created_at TEXT NOT NULL, published_at TEXT NOT NULL DEFAULT '',
        labels TEXT NOT NULL CHECK(json_type(labels)='array'),
        PRIMARY KEY(database_id, study_id, set_id, revision)
    )`)
	if err != nil {
		return err
	}
	return initReview(db)
}

func (a AnnotationStore) encodeLabels(labels []Label) (json.RawMessage, error) {
	if labels == nil {
		return nil, domain.InvalidArgument("labels must be an array")
	}
	channels := make(map[uint16]bool, len(a.Channels))
	for _, ch := range a.Channels {
		channels[ch.ChannelID] = true
	}
	ids := make(map[string]bool, len(labels))
	for i := range labels {
		l := &labels[i]
		l.Label = strings.TrimSpace(l.Label)
		if l.Label == "" || l.StartUS == nil || l.EndUS == nil || *l.StartUS < 0 || *l.EndUS < *l.StartUS {
			return nil, domain.InvalidArgument("each label requires label and 0 <= start_us <= end_us")
		}
		if l.ChannelID != nil && !channels[*l.ChannelID] {
			return nil, domain.InvalidArgument("unknown channel_id")
		}
		if l.Confidence != nil && !(*l.Confidence >= 0 && *l.Confidence <= 1) {
			return nil, domain.InvalidArgument("confidence must be in [0,1]")
		}
		l.ID = strings.TrimSpace(l.ID)
		if l.ID == "" {
			l.ID = rand.Text()
		}
		if ids[l.ID] {
			return nil, domain.InvalidArgument("duplicate label_id in revision")
		}
		ids[l.ID] = true
	}
	return json.Marshal(labels)
}

const annotationFields = `set_id, revision, name, owner, created_at, published_at`

func readAnnotation(row *sql.Row, id string) (AnnotationVersion, error) {
	var v AnnotationVersion
	var labels string
	err := row.Scan(&v.SetID, &v.Revision, &v.Name, &v.Owner, &v.CreatedAt, &v.PublishedAt, &labels)
	if errors.Is(err, sql.ErrNoRows) {
		return v, domain.NotFound("annotation version", id)
	}
	v.Labels = json.RawMessage(labels)
	return v, err
}

func (a AnnotationStore) Create(ctx context.Context, name string, labels []Label) (AnnotationVersion, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return AnnotationVersion{}, domain.InvalidArgument("name is required")
	}
	raw, err := a.encodeLabels(labels)
	if err != nil {
		return AnnotationVersion{}, err
	}
	id := rand.Text()
	return readAnnotation(a.DB.QueryRowContext(ctx,
		`INSERT INTO annotation_versions(database_id,study_id,set_id,revision,name,owner,created_at,labels)
         VALUES(?,?,?,1,?,?,?,?) RETURNING `+annotationFields+`, labels`,
		a.Database, a.StudyID, id, name, a.Actor, time.Now().UTC().Format(time.RFC3339Nano), string(raw)), id)
}

// Revise appends a full snapshot. The insert and the base revision check are a
// single statement so two editors cannot both save against the same version.
func (a AnnotationStore) Revise(ctx context.Context, id string, base int64, labels []Label) (AnnotationVersion, error) {
	if base < 1 {
		return AnnotationVersion{}, domain.InvalidArgument("positive base_revision is required")
	}
	raw, err := a.encodeLabels(labels)
	if err != nil {
		return AnnotationVersion{}, err
	}
	row := a.DB.QueryRowContext(ctx, `INSERT INTO annotation_versions(database_id,study_id,set_id,revision,name,owner,created_at,labels)
        SELECT database_id, study_id, set_id, revision+1, name, owner, ?, ?
        FROM annotation_versions WHERE database_id=? AND study_id=? AND set_id=? AND owner=? AND revision=?
        AND NOT EXISTS (SELECT 1 FROM annotation_tasks t WHERE t.published_set=annotation_versions.set_id)
        ON CONFLICT(database_id,study_id,set_id,revision) DO NOTHING
        RETURNING `+annotationFields+`, labels`,
		time.Now().UTC().Format(time.RFC3339Nano), string(raw), a.Database, a.StudyID, id, a.Actor, base)
	return a.saved(ctx, id, row)
}

func (a AnnotationStore) Publish(ctx context.Context, id string, revision int64) (AnnotationVersion, error) {
	if revision < 1 {
		return AnnotationVersion{}, domain.InvalidArgument("positive revision is required")
	}
	row := a.DB.QueryRowContext(ctx, `UPDATE annotation_versions SET published_at=?
        WHERE database_id=? AND study_id=? AND set_id=? AND owner=? AND revision=? AND published_at=''
        AND revision=(SELECT MAX(revision) FROM annotation_versions WHERE database_id=? AND study_id=? AND set_id=?)
        RETURNING `+annotationFields+`, labels`,
		time.Now().UTC().Format(time.RFC3339Nano), a.Database, a.StudyID, id, a.Actor, revision, a.Database, a.StudyID, id)
	return a.saved(ctx, id, row)
}

func (a AnnotationStore) saved(ctx context.Context, id string, row *sql.Row) (AnnotationVersion, error) {
	v, err := readAnnotation(row, id)
	if errors.Is(err, domain.ErrNotFound) {
		var owned bool
		if err := a.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM annotation_versions
            WHERE database_id=? AND study_id=? AND set_id=? AND owner=?)`, a.Database, a.StudyID, id, a.Actor).Scan(&owned); err != nil {
			return v, err
		}
		if owned {
			return v, domain.Conflict("stale or already published annotation revision")
		}
	}
	return v, err
}

// Version returns the latest visible revision for revision zero.
func (a AnnotationStore) Version(ctx context.Context, id string, revision int64) (AnnotationVersion, error) {
	return readAnnotation(a.DB.QueryRowContext(ctx, `SELECT `+annotationFields+`, labels FROM annotation_versions
        WHERE database_id=? AND study_id=? AND set_id=? AND (owner=? OR published_at<>'')
        AND (?=0 OR revision=?) ORDER BY revision DESC LIMIT 1`, a.Database, a.StudyID, id, a.Actor, revision, revision), id)
}

// History returns metadata alone. Drafts are private even when previous
// revisions of the same set have been published.
func (a AnnotationStore) History(ctx context.Context, id string) ([]AnnotationVersion, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT `+annotationFields+` FROM annotation_versions
        WHERE database_id=? AND study_id=? AND (owner=? OR published_at<>'') AND (?='' OR set_id=?)
        ORDER BY set_id, revision DESC`, a.Database, a.StudyID, a.Actor, id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	versions := []AnnotationVersion{}
	for rows.Next() {
		var v AnnotationVersion
		if err := rows.Scan(&v.SetID, &v.Revision, &v.Name, &v.Owner, &v.CreatedAt, &v.PublishedAt); err != nil {
			return nil, err
		}
		versions = append(versions, v)
	}
	return versions, rows.Err()
}

// PublishedLabels deliberately requires an exact published revision, even for
// the owner. Dataset creation must never silently switch to a newer draft.
func PublishedLabels(ctx context.Context, db *sql.DB, database, studyID, setID string, revision int64) (json.RawMessage, error) {
	var raw string
	err := db.QueryRowContext(ctx, `SELECT labels FROM annotation_versions
        WHERE database_id=? AND study_id=? AND set_id=? AND revision=? AND published_at<>''`,
		database, studyID, setID, revision).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("published annotation version", setID)
	}
	return json.RawMessage(raw), err
}
