package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/EEG-DB/eeg-db/internal/application"

	domain "github.com/EEG-DB/eegdb-storage"
)

// AnnotationStore is scoped to one authenticated account and one recording.
// Labels are independent of acquisition events and detector-owned quality marks.
type AnnotationStore struct {
	Storage                  application.AnnotationService
	DB                       *sql.DB
	Database, StudyID, Actor string
	Channels                 []domain.ChannelDef
}

type Label = domain.Annotation

type AnnotationVersion struct {
	Layer       *domain.AnnotationLayer `json:"layer,omitempty"`
	SetID       string                  `json:"set_id"`
	Revision    int64                   `json:"revision"`
	Name        string                  `json:"name"`
	Owner       string                  `json:"owner"`
	CreatedAt   string                  `json:"created_at"`
	PublishedAt string                  `json:"published_at,omitempty"`
	Labels      json.RawMessage         `json:"labels,omitempty"`
}

func InitAnnotations(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS annotation_owners (
 database_id TEXT NOT NULL, study_id TEXT NOT NULL, set_id TEXT NOT NULL, owner TEXT NOT NULL,
 PRIMARY KEY(database_id,study_id,set_id));
 CREATE TABLE IF NOT EXISTS annotation_publications (
 database_id TEXT NOT NULL, study_id TEXT NOT NULL, set_id TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision>0), published_at TEXT NOT NULL,
 PRIMARY KEY(database_id,study_id,set_id,revision));`)
	if err != nil {
		return err
	}
	return initReview(db)
}

// Task submissions are private workflow records. Use the same validation as
// ordinary storage revisions before a reviewer sees them.
func (a AnnotationStore) encodeLabels(labels []Label) (json.RawMessage, error) {
	normalized, err := domain.NormalizeAnnotations(labels, a.Channels)
	if err != nil {
		return nil, err
	}
	return marshalLabels(normalized)
}

// Protobuf v1 carries free text in attributes. Use the same representation
// for HTTP, task submissions, and frozen manifests without mutating Storage.
func marshalLabels(labels []Label) (json.RawMessage, error) {
	var copied bool
	for i, l := range labels {
		if l.Description == "" {
			continue
		}
		if !copied {
			labels = slices.Clone(labels)
			copied = true
		}
		attrs := map[string]string{"description": l.Description}
		maps.Copy(attrs, l.Attributes)
		labels[i].Attributes = attrs
		labels[i].Description = ""
	}
	return json.Marshal(labels)
}

func version(r domain.AnnotationRevision, owner, published string) (AnnotationVersion, error) {
	v := AnnotationVersion{Layer: r.Layer, SetID: r.SetID, Revision: r.Revision, Name: r.Name, CreatedAt: r.CreatedAt, Owner: owner, PublishedAt: published}
	if r.Labels != nil {
		raw, err := marshalLabels(r.Labels)
		if err != nil {
			return v, err
		}
		v.Labels = raw
	}
	return v, nil
}

func (a AnnotationStore) Create(ctx context.Context, name string, labels []Label) (AnnotationVersion, error) {
	return a.create(ctx, name, labels, "")
}

// Storage commits first. Only a committed platform owner makes a set visible
// remotely. A failed registration removes the newly allocated set.
func (a AnnotationStore) create(ctx context.Context, name string, labels []Label, task string) (AnnotationVersion, error) {
	return a.createSet(ctx, name, labels, task, nil)
}

func (a AnnotationStore) CreateInLayer(ctx context.Context, name string, labels []Label, layer *domain.AnnotationLayer) (AnnotationVersion, error) {
	return a.createSet(ctx, name, labels, "", layer)
}
func (a AnnotationStore) createSet(ctx context.Context, name string, labels []Label, task string, layer *domain.AnnotationLayer) (AnnotationVersion, error) {
	r, err := a.Storage.CreateAnnotationSet(ctx, a.StudyID, domain.AnnotationSetInfo{Name: name, Layer: layer}, labels)
	if err != nil {
		return AnnotationVersion{}, err
	}
	v, err := a.register(ctx, r, task)
	if err != nil {
		cleanup := a.Storage.DeleteAnnotationSet(context.WithoutCancel(ctx), a.StudyID, r.SetID)
		return AnnotationVersion{}, errors.Join(err, cleanup)
	}
	return v, nil
}

func (a AnnotationStore) register(ctx context.Context, r domain.AnnotationRevision, task string) (AnnotationVersion, error) {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return AnnotationVersion{}, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, "INSERT INTO annotation_owners(database_id,study_id,set_id,owner) VALUES(?,?,?,?)", a.Database, a.StudyID, r.SetID, a.Actor)
	if err != nil {
		return AnnotationVersion{}, err
	}
	var published string
	if task != "" {
		res, err := tx.ExecContext(ctx, `UPDATE annotation_tasks SET published_set=?
 WHERE task_id=? AND database_id=? AND study_id=? AND reviewer=? AND reviewed_at<>'' AND published_set IS NULL`, r.SetID, task, a.Database, a.StudyID, a.Actor)
		if err != nil {
			return AnnotationVersion{}, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return AnnotationVersion{}, err
		}
		if n == 0 {
			return AnnotationVersion{}, domain.Conflict("consensus already published")
		}
		published, err = a.markPublished(ctx, tx, r.SetID, r.Revision)
		if err != nil {
			return AnnotationVersion{}, err
		}
	}
	v, err := version(r, a.Actor, published)
	if err != nil {
		return v, err
	}
	return v, tx.Commit()
}

func (a AnnotationStore) requireOwner(ctx context.Context, id string) error {
	var immutable bool
	err := a.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM annotation_tasks t WHERE t.published_set=o.set_id)
 FROM annotation_owners o WHERE database_id=? AND study_id=? AND set_id=? AND owner=?`, a.Database, a.StudyID, id, a.Actor).Scan(&immutable)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.NotFound("annotation set", id)
	}
	if immutable {
		return domain.Conflict("published consensus is immutable")
	}
	return err
}

func (a AnnotationStore) Revise(ctx context.Context, id string, base int64, labels []Label) (AnnotationVersion, error) {
	if labels == nil {
		return AnnotationVersion{}, domain.InvalidArgument("labels must be an array")
	}
	if err := a.requireOwner(ctx, id); err != nil {
		return AnnotationVersion{}, err
	}
	r, err := a.Storage.SaveAnnotationRevision(ctx, a.StudyID, id, base, labels)
	if err != nil {
		return AnnotationVersion{}, err
	}
	return version(r, a.Actor, "")
}

func (a AnnotationStore) markPublished(ctx context.Context, tx *sql.Tx, id string, revision int64) (string, error) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := tx.ExecContext(ctx, `INSERT INTO annotation_publications(database_id,study_id,set_id,revision,published_at)
 VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`, a.Database, a.StudyID, id, revision, now)
	if err != nil {
		return "", err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "", domain.Conflict("already published annotation revision")
	}
	return now, nil
}

func (a AnnotationStore) Publish(ctx context.Context, id string, revision int64) (AnnotationVersion, error) {
	if revision < 1 {
		return AnnotationVersion{}, domain.InvalidArgument("positive revision is required")
	}
	if err := a.requireOwner(ctx, id); err != nil {
		return AnnotationVersion{}, err
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return AnnotationVersion{}, err
	}
	defer tx.Rollback()
	published, err := a.markPublished(ctx, tx, id, revision)
	if err != nil {
		return AnnotationVersion{}, err
	}
	r, err := a.Storage.GetAnnotationRevision(ctx, a.StudyID, id, 0)
	if err != nil {
		return AnnotationVersion{}, err
	}
	if r.Revision != revision {
		return AnnotationVersion{}, domain.Conflict("stale annotation revision")
	}
	v, err := version(r, a.Actor, published)
	if err != nil {
		return v, err
	}
	return v, tx.Commit()
}

// Version resolves the latest visible revision, never a private draft of
// another user. A missing grant and a nonexistent set have identical results.
func (a AnnotationStore) Version(ctx context.Context, id string, revision int64) (AnnotationVersion, error) {
	var owner, published string
	var visible int64
	err := a.DB.QueryRowContext(ctx, `SELECT o.owner,COALESCE(p.revision,0),COALESCE(p.published_at,'')
        FROM annotation_owners o LEFT JOIN annotation_publications p
          ON o.database_id=p.database_id AND o.study_id=p.study_id AND o.set_id=p.set_id
          AND (?=0 OR p.revision=?)
        WHERE o.database_id=? AND o.study_id=? AND o.set_id=? AND (o.owner=? OR p.revision IS NOT NULL)
        ORDER BY p.revision DESC LIMIT 1`, revision, revision, a.Database, a.StudyID, id, a.Actor).Scan(&owner, &visible, &published)
	if errors.Is(err, sql.ErrNoRows) {
		return AnnotationVersion{}, domain.NotFound("annotation version", id)
	}
	if err != nil {
		return AnnotationVersion{}, err
	}
	if owner != a.Actor {
		revision = visible
	}
	r, err := a.Storage.GetAnnotationRevision(ctx, a.StudyID, id, revision)
	if err != nil {
		return AnnotationVersion{}, err
	}
	if r.Revision != visible {
		published = ""
	}
	return version(r, owner, published)
}

func (a AnnotationStore) History(ctx context.Context, id string) ([]AnnotationVersion, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT o.set_id,o.owner,COALESCE(p.revision,0),COALESCE(p.published_at,'')
 FROM annotation_owners o LEFT JOIN annotation_publications p USING(database_id,study_id,set_id)
 WHERE o.database_id=? AND o.study_id=? AND (o.owner=? OR p.revision IS NOT NULL) AND (?='' OR o.set_id=?)`, a.Database, a.StudyID, a.Actor, id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	owners := map[string]string{}
	type key struct {
		id  string
		rev int64
	}
	publications := map[key]string{}
	for rows.Next() {
		var k key
		var owner, published string
		if err = rows.Scan(&k.id, &owner, &k.rev, &published); err != nil {
			return nil, err
		}
		owners[k.id] = owner
		publications[k] = published
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	out := []AnnotationVersion{}
	if len(owners) == 0 {
		return out, nil
	}
	history, err := a.Storage.AnnotationHistory(ctx, a.StudyID, id)
	if err != nil {
		return nil, err
	}
	for _, r := range history {
		owner, ok := owners[r.SetID]
		published := publications[key{r.SetID, r.Revision}]
		if !ok || owner != a.Actor && published == "" {
			continue
		}
		v, err := version(r, owner, published)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Frozen datasets require an exact publication, including for the owner.
func PublishedLabels(ctx context.Context, db *sql.DB, storage application.AnnotationService, database, studyID, setID string, revision int64) (json.RawMessage, error) {
	var one int
	err := db.QueryRowContext(ctx, `SELECT 1 FROM annotation_publications WHERE database_id=? AND study_id=? AND set_id=? AND revision=?`, database, studyID, setID, revision).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("published annotation version", setID)
	}
	if err != nil {
		return nil, err
	}
	r, err := storage.GetAnnotationRevision(ctx, studyID, setID, revision)
	if err != nil {
		return nil, err
	}
	return marshalLabels(r.Labels)
}
