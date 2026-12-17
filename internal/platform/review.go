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

// A task's creator adjudicates the submissions and cannot be an annotator.
// Submissions are stored separately so draft/public set APIs never expose them.
type ReviewTask struct {
	ID          string          `json:"task_id"`
	Name        string          `json:"name"`
	Reviewer    string          `json:"reviewer"`
	Status      string          `json:"status"`
	CreatedAt   string          `json:"created_at"`
	Submissions []Submission    `json:"submissions,omitempty"`
	ReviewedAt  string          `json:"reviewed_at,omitempty"`
	Note        string          `json:"note,omitempty"`
	Consensus   json.RawMessage `json:"consensus,omitempty"`
	SetID       string          `json:"set_id,omitempty"`
	Revision    int64           `json:"revision,omitempty"`
}

type Submission struct {
	Annotator   string          `json:"annotator"`
	SubmittedAt string          `json:"submitted_at,omitempty"`
	Labels      json.RawMessage `json:"labels,omitempty"`
}

func initReview(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS annotation_tasks (
        task_id TEXT PRIMARY KEY, database_id TEXT NOT NULL, study_id TEXT NOT NULL,
        name TEXT NOT NULL, reviewer TEXT NOT NULL, created_at TEXT NOT NULL,
        reviewed_at TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '',
        consensus TEXT, published_set TEXT UNIQUE
    );
    CREATE INDEX IF NOT EXISTS annotation_tasks_scope ON annotation_tasks(database_id,study_id);
    CREATE TABLE IF NOT EXISTS annotation_submissions (
        task_id TEXT NOT NULL REFERENCES annotation_tasks(task_id), annotator TEXT NOT NULL,
        submitted_at TEXT NOT NULL DEFAULT '', labels TEXT,
        PRIMARY KEY(task_id,annotator)
    );`)
	return err
}

func (a AnnotationStore) CreateTask(ctx context.Context, name string, annotators []string) (ReviewTask, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(annotators) < 2 {
		return ReviewTask{}, domain.InvalidArgument("a task name and at least two annotators are required")
	}
	seen := map[string]bool{a.Actor: true}
	for _, actor := range annotators {
		if actor == "" || actor != strings.TrimSpace(actor) || seen[actor] {
			return ReviewTask{}, domain.InvalidArgument("reviewer and annotators must be distinct accounts")
		}
		seen[actor] = true
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return ReviewTask{}, err
	}
	defer tx.Rollback()
	id := rand.Text()
	_, err = tx.ExecContext(ctx, `INSERT INTO annotation_tasks(task_id,database_id,study_id,name,reviewer,created_at)
        VALUES(?,?,?,?,?,?)`, id, a.Database, a.StudyID, name, a.Actor, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return ReviewTask{}, err
	}
	for _, actor := range annotators {
		if _, err = tx.ExecContext(ctx, `INSERT INTO annotation_submissions(task_id,annotator) VALUES(?,?)`, id, actor); err != nil {
			return ReviewTask{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return ReviewTask{}, err
	}
	return a.Task(ctx, id)
}

const reviewPending = `EXISTS (SELECT 1 FROM annotation_submissions s WHERE s.task_id=t.task_id AND s.submitted_at='')`

const reviewSelect = `SELECT t.task_id,t.name,t.reviewer,t.created_at,COALESCE(t.published_set,''),
    CASE WHEN t.published_set IS NOT NULL THEN 'published'
        WHEN t.reviewed_at<>'' THEN 'reviewed'
        WHEN ` + reviewPending + ` THEN 'collecting' ELSE 'ready' END
    FROM annotation_tasks t WHERE t.database_id=? AND t.study_id=? AND
    (t.reviewer=? OR EXISTS(SELECT 1 FROM annotation_submissions s WHERE s.task_id=t.task_id AND s.annotator=?))`

func (a AnnotationStore) Tasks(ctx context.Context) ([]ReviewTask, error) {
	rows, err := a.DB.QueryContext(ctx, reviewSelect+` ORDER BY t.created_at DESC, t.task_id`, a.Database, a.StudyID, a.Actor, a.Actor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := []ReviewTask{}
	for rows.Next() {
		var task ReviewTask
		if err := task.scan(rows); err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

func (t *ReviewTask) scan(row interface{ Scan(...any) error }) error {
	err := row.Scan(&t.ID, &t.Name, &t.Reviewer, &t.CreatedAt, &t.SetID, &t.Status)
	if t.SetID != "" {
		t.Revision = 1
	}
	return err
}

// Task filters submissions in SQL. Annotators see only their own work even
// after publication. The reviewer sees labels only after all have submitted.
func (a AnnotationStore) Task(ctx context.Context, id string) (ReviewTask, error) {
	tx, err := a.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ReviewTask{}, err
	}
	defer tx.Rollback()
	var task ReviewTask
	err = task.scan(tx.QueryRowContext(ctx, reviewSelect+` AND t.task_id=?`, a.Database, a.StudyID, a.Actor, a.Actor, id))
	if errors.Is(err, sql.ErrNoRows) {
		return task, domain.NotFound("annotation task", id)
	}
	if err != nil {
		return task, err
	}
	reviewer := task.Reviewer == a.Actor
	if reviewer && (task.Status == "reviewed" || task.Status == "published") {
		var labels string
		err = tx.QueryRowContext(ctx, `SELECT reviewed_at,note,consensus FROM annotation_tasks WHERE task_id=?`, id).
			Scan(&task.ReviewedAt, &task.Note, &labels)
		if err != nil {
			return task, err
		}
		task.Consensus = json.RawMessage(labels)
	}
	rows, err := tx.QueryContext(ctx, `SELECT annotator,submitted_at,
        CASE WHEN ? OR annotator=? THEN COALESCE(labels,'') ELSE '' END
        FROM annotation_submissions WHERE task_id=? AND (? OR annotator=?) ORDER BY annotator`,
		reviewer && task.Status != "collecting", a.Actor, id, reviewer, a.Actor)
	if err != nil {
		return task, err
	}
	defer rows.Close()
	for rows.Next() {
		var sub Submission
		var labels string
		if err := rows.Scan(&sub.Annotator, &sub.SubmittedAt, &labels); err != nil {
			return task, err
		}
		if labels != "" {
			sub.Labels = json.RawMessage(labels)
		}
		task.Submissions = append(task.Submissions, sub)
	}
	return task, rows.Err()
}

// SubmitLabels permits exactly one submission per assigned account.
func (a AnnotationStore) SubmitLabels(ctx context.Context, id string, labels []Label) (Submission, error) {
	raw, err := a.encodeLabels(labels)
	if err != nil {
		return Submission{}, err
	}
	sub := Submission{Annotator: a.Actor, SubmittedAt: time.Now().UTC().Format(time.RFC3339Nano), Labels: raw}
	res, err := a.DB.ExecContext(ctx, `UPDATE annotation_submissions SET submitted_at=?,labels=?
        WHERE task_id=? AND annotator=? AND submitted_at='' AND EXISTS (
            SELECT 1 FROM annotation_tasks t WHERE t.task_id=? AND t.database_id=? AND t.study_id=? AND t.reviewed_at=''
        )`, sub.SubmittedAt, string(raw), id, a.Actor, id, a.Database, a.StudyID)
	if err != nil {
		return Submission{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Submission{}, err
	}
	if n == 0 {
		return Submission{}, domain.Conflict("assignment unavailable or already submitted")
	}
	return sub, nil
}

// ReviewLabels makes a one-time, explicit human decision. Empty consensus
// labels mean that the reviewer found no matching intervals.
func (a AnnotationStore) ReviewLabels(ctx context.Context, id, note string, labels []Label) (ReviewTask, error) {
	note = strings.TrimSpace(note)
	if note == "" {
		return ReviewTask{}, domain.InvalidArgument("review note is required")
	}
	raw, err := a.encodeLabels(labels)
	if err != nil {
		return ReviewTask{}, err
	}
	res, err := a.DB.ExecContext(ctx, `UPDATE annotation_tasks AS t SET reviewed_at=?,note=?,consensus=?
        WHERE task_id=? AND database_id=? AND study_id=? AND reviewer=? AND reviewed_at='' AND NOT `+reviewPending,
		time.Now().UTC().Format(time.RFC3339Nano), note, string(raw), id, a.Database, a.StudyID, a.Actor)
	if err != nil {
		return ReviewTask{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return ReviewTask{}, err
	}
	if n == 0 {
		return ReviewTask{}, domain.Conflict("review unavailable, incomplete or already decided")
	}
	return a.Task(ctx, id)
}

// PublishConsensus links a new immutable version to the decision in the
// same transaction. No draft or participant submission becomes public.
func (a AnnotationStore) PublishConsensus(ctx context.Context, id string) (AnnotationVersion, error) {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return AnnotationVersion{}, err
	}
	defer tx.Rollback()
	setID := rand.Text()
	res, err := tx.ExecContext(ctx, `UPDATE annotation_tasks SET published_set=?
        WHERE task_id=? AND database_id=? AND study_id=? AND reviewer=? AND reviewed_at<>'' AND published_set IS NULL`,
		setID, id, a.Database, a.StudyID, a.Actor)
	if err != nil {
		return AnnotationVersion{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return AnnotationVersion{}, err
	}
	if n == 0 {
		return AnnotationVersion{}, domain.Conflict("consensus unavailable, unreviewed or already published")
	}
	row := tx.QueryRowContext(ctx, `INSERT INTO annotation_versions(database_id,study_id,set_id,revision,name,owner,created_at,published_at,labels)
        SELECT database_id,study_id,published_set,1,name,reviewer,reviewed_at,?,consensus FROM annotation_tasks WHERE task_id=?
        RETURNING `+annotationFields+`,labels`, time.Now().UTC().Format(time.RFC3339Nano), id)
	v, err := readAnnotation(row, setID)
	if err != nil {
		return AnnotationVersion{}, err
	}
	return v, tx.Commit()
}
