package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	storage "github.com/EEG-DB/eegdb-storage"
)

func (a *Archive) List(ctx context.Context, scope string) ([]DatasetSummary, error) {
	rows, err := a.db.QueryContext(ctx, "SELECT id,name,version,created FROM datasets WHERE scope=? ORDER BY rowid DESC", scope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []DatasetSummary{}
	for rows.Next() {
		var d DatasetSummary
		if err := rows.Scan(&d.SnapshotID, &d.Name, &d.Version, &d.Created); err != nil {
			return nil, err
		}
		items = append(items, d)
	}
	return items, rows.Err()
}

func (a *Archive) Manifest(ctx context.Context, scope, id string) (Dataset, error) {
	var raw []byte
	var d Dataset
	err := a.db.QueryRowContext(ctx, "SELECT manifest FROM datasets WHERE scope=? AND id=?", scope, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return d, storage.NotFound("dataset", id)
	}
	if err != nil {
		return d, err
	}
	err = json.Unmarshal(raw, &d)
	return d, err
}

type LeakageReport struct {
	Clear             bool       `json:"clear"`
	Unresolved        []string   `json:"unresolved"`
	Overlap           [][]string `json:"overlap"`
	AssignmentChanged []string   `json:"assignment_changed"`
}

// Re-evaluate after an administrator resolves or undoes a linkage. Never
// mutate a published split, and don't expose the registry's person IDs.
func (a *Archive) Check(ctx context.Context, scope, id string) (LeakageReport, error) {
	out := LeakageReport{Unresolved: []string{}, Overlap: [][]string{}, AssignmentChanged: []string{}}
	d, err := a.Manifest(ctx, scope, id)
	if err != nil {
		return out, err
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var key []byte
	if err := tx.QueryRowContext(ctx, "SELECT secret FROM registry_key WHERE id=1").Scan(&key); err != nil {
		return out, err
	}
	first := map[string]Member{}
	for _, member := range d.Members {
		link, err := personLink(ctx, tx, scope, member.StudyID)
		if err != nil {
			return out, err
		}
		if link.State != "linked" {
			out.Unresolved = append(out.Unresolved, member.StudyID)
		}
		if subjectKey(key, scope, d.Name, link.PersonID) != member.SubjectID {
			out.AssignmentChanged = append(out.AssignmentChanged, member.StudyID)
		}
		if link.PersonID == "" {
			continue
		}
		if prev, ok := first[link.PersonID]; ok {
			if prev.Split != member.Split {
				out.Overlap = append(out.Overlap, []string{prev.StudyID, member.StudyID})
			}
		} else {
			first[link.PersonID] = member
		}
	}
	out.Clear = len(out.Unresolved)+len(out.Overlap)+len(out.AssignmentChanged) == 0
	return out, nil
}

// Snapshot only resolves studies explicitly listed in a frozen version.
// It serves no unversioned signals and cannot follow a live Study update.
type Snapshot struct {
	archive *Archive
	id      string
	scope   string
}

func (a *Archive) Snapshot(ctx context.Context, scope, id string) (*Snapshot, error) {
	var found bool
	if err := a.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM datasets WHERE scope=? AND id=?)", scope, id).Scan(&found); err != nil {
		return nil, err
	}
	if !found {
		return nil, storage.NotFound("dataset", id)
	}
	return &Snapshot{a, id, scope}, nil
}

func (s *Snapshot) archiveID(ctx context.Context, study string) (string, error) {
	var id string
	err := s.archive.db.QueryRowContext(ctx, `SELECT archive_id FROM dataset_members m
 JOIN datasets d ON d.id=m.dataset WHERE d.scope=? AND d.id=? AND m.study=?`, s.scope, s.id, study).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", storage.NotFound("dataset member", study)
	}
	return id, err
}

func (s *Snapshot) GetStudyMetadata(ctx context.Context, study string) (*storage.StudyMetadata, error) {
	id, err := s.archiveID(ctx, study)
	if err != nil {
		return nil, err
	}
	meta, err := s.archive.signals.GetStudyMetadata(ctx, id)
	if err != nil {
		return nil, err
	}
	copied := *meta
	copied.StudyID, copied.Name = study, study
	return &copied, nil
}

func (s *Snapshot) QueryChannelsByIndex(ctx context.Context, study string, ranges map[uint16]storage.IndexRange) (map[uint16]storage.SampleBatch, error) {
	id, err := s.archiveID(ctx, study)
	if err != nil {
		return nil, err
	}
	return s.archive.signals.QueryChannelsByIndex(ctx, id, ranges)
}
