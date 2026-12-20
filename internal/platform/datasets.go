package platform

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/EEG-DB/eeg-db/internal/application"
	storage "github.com/EEG-DB/eegdb-storage"
)

// The archive is an embedded, lossless EEGDB database outside the public
// catalog. Only the manifest links its random storage keys to recordings.
type Archive struct {
	db         *sql.DB
	signals    *storage.Database
	publishing chan struct{}
}

func OpenArchive(db *sql.DB, root string) (*Archive, error) {
	_, err := db.Exec(`
 CREATE TABLE IF NOT EXISTS datasets(
   id TEXT PRIMARY KEY, scope TEXT NOT NULL, name TEXT NOT NULL, version TEXT NOT NULL,
   operator TEXT NOT NULL, created TEXT NOT NULL, manifest TEXT NOT NULL,
   UNIQUE(scope,name,version));
 CREATE TABLE IF NOT EXISTS archived_signals(
   scope TEXT NOT NULL, signal_sha TEXT NOT NULL, archive_id TEXT NOT NULL UNIQUE,
   PRIMARY KEY(scope,signal_sha));
 CREATE TABLE IF NOT EXISTS dataset_members(
   dataset TEXT NOT NULL REFERENCES datasets(id), study TEXT NOT NULL,
   archive_id TEXT NOT NULL REFERENCES archived_signals(archive_id), PRIMARY KEY(dataset,study));`)
	if err != nil {
		return nil, err
	}
	options := storage.DefaultDatabaseOptions()
	options.DataDir = filepath.Join(root, "platform", "signals")
	options.DatabaseID = "archive"
	signals, err := storage.OpenDatabase(options)
	if err != nil {
		return nil, err
	}
	return &Archive{db: db, signals: signals, publishing: make(chan struct{}, 1)}, nil
}
func (a *Archive) Close() error { return a.signals.Close() }

type Selection struct {
	StudyID  string `json:"study_id"`
	SetID    string `json:"set_id,omitempty"`
	Revision int64  `json:"revision,omitempty"`
}
type DatasetRequest struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Seed    int64  `json:"seed"`
	// Relative weights for train, validation, test (in that order).
	Weights []int       `json:"weights"`
	Members []Selection `json:"members"`
}
type DatasetSummary struct {
	SnapshotID string `json:"snapshot_id"`
	Name       string `json:"name"`
	Version    string `json:"version"`
	Created    string `json:"created"`
}
type Dataset struct {
	DatasetSummary
	Seed               int64    `json:"seed"`
	Weights            []int    `json:"weights"`
	FingerprintVersion string   `json:"fingerprint_version"`
	Members            []Member `json:"members"`
}
type FrozenChannel struct {
	storage.ChannelDef
	End uint64 `json:"end_index_exclusive"`
}
type Member struct {
	Selection
	SubjectID string          `json:"subject_id"`
	Split     string          `json:"split"`
	SignalSHA string          `json:"signal_sha256"`
	SourceSHA string          `json:"source_sha256,omitempty"`
	Channels  []FrozenChannel `json:"channels"`
	Labels    json.RawMessage `json:"labels"`
}

func (r *DatasetRequest) validate() error {
	r.Name = strings.TrimSpace(r.Name)
	r.Version = strings.TrimSpace(r.Version)
	if r.Name == "" || r.Version == "" || len(r.Name) > 128 || len(r.Version) > 64 || len(r.Members) == 0 {
		return storage.InvalidArgument("dataset name (1-128 bytes), version (1-64 bytes) and members required")
	}
	if r.Weights == nil {
		r.Weights = []int{80, 10, 10}
	}
	if len(r.Weights) != 3 || slices.Min(r.Weights) < 0 || slices.Max(r.Weights) > 10000 || slices.Max(r.Weights) == 0 {
		return storage.InvalidArgument("three integer weights in 0..10000 with positive sum required")
	}
	seen := map[string]bool{}
	for _, m := range r.Members {
		if strings.TrimSpace(m.StudyID) == "" || seen[m.StudyID] {
			return storage.InvalidArgument("study IDs must be distinct and nonempty")
		}
		if (m.SetID == "") != (m.Revision == 0) || m.Revision < 0 {
			return storage.InvalidArgument("set_id requires an exact positive revision")
		}
		seen[m.StudyID] = true
	}
	return nil
}

// Assign whole subjects in a reproducible order. Largest remainders account
// for indivisible people without putting any in a zero-weight split.
func splitPeople(people []string, seed int64, weights []int) map[string]string {
	result := map[string]string{}
	for _, person := range people {
		result[person] = ""
	}
	keys := make([]string, 0, len(result))
	order := map[string]string{}
	for p := range result {
		keys = append(keys, p)
		h := sha256.Sum256([]byte(strconv.FormatInt(seed, 10) + "/" + p))
		order[p] = hex.EncodeToString(h[:])
	}
	slices.SortFunc(keys, func(a, b string) int { return strings.Compare(order[a], order[b]) })
	total := weights[0] + weights[1] + weights[2]
	counts, remainders := make([]int, 3), make([]int, 3)
	left := len(keys)
	for i, w := range weights {
		counts[i], remainders[i] = len(keys)*w/total, len(keys)*w%total
		left -= counts[i]
	}
	for ; left > 0; left-- {
		i := slices.Index(remainders, slices.Max(remainders))
		counts[i]++
		remainders[i] = -1
	}
	offset := 0
	for i, name := range []string{"train", "validation", "test"} {
		for _, p := range keys[offset : offset+counts[i]] {
			result[p] = name
		}
		offset += counts[i]
	}
	return result
}

func checkAssignments(ctx context.Context, tx *sql.Tx, scope string, members []Selection) ([]string, error) {
	people := make([]string, len(members))
	for i, m := range members {
		link, err := personLink(ctx, tx, scope, m.StudyID)
		if err != nil {
			return nil, err
		}
		if link.State != "linked" {
			return nil, storage.Conflict("resolve person assignment before freezing study " + m.StudyID)
		}
		people[i] = link.PersonID
	}
	return people, nil
}

// Freeze publishes all references in one transaction after the copies are
// durable. No SQL transaction or write barrier is held during signal I/O.
func (a *Archive) Freeze(ctx context.Context, scope, operator string, src application.TCPServices, req DatasetRequest, readLimit int) (*Dataset, error) {
	if err := req.validate(); err != nil {
		return nil, err
	}
	select {
	case a.publishing <- struct{}{}:
		defer func() { <-a.publishing }()
	default:
		return nil, fmt.Errorf("%w: another version is being published", storage.ErrBusy)
	}
	var exists bool
	if err := a.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM datasets WHERE scope=? AND name=? AND version=?)", scope, req.Name, req.Version).Scan(&exists); err != nil {
		return nil, err
	}
	if exists {
		return nil, storage.Conflict("dataset version already exists")
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	people, err := checkAssignments(ctx, tx, scope, req.Members)
	tx.Rollback()
	if err != nil {
		return nil, err
	}
	splits := splitPeople(people, req.Seed, req.Weights)
	dataset := &Dataset{DatasetSummary: DatasetSummary{SnapshotID: rand.Text(), Name: req.Name, Version: req.Version, Created: time.Now().UTC().Format(time.RFC3339Nano)}, Seed: req.Seed, Weights: req.Weights, FingerprintVersion: application.FingerprintVersion}
	var key []byte
	if err := a.db.QueryRowContext(ctx, "SELECT secret FROM registry_key WHERE id=1").Scan(&key); err != nil {
		return nil, err
	}
	files, signals := map[string]string{}, map[string]string{}
	staged := map[string]string{}
	committed := false
	defer func() {
		if !committed {
			for _, id := range staged {
				_ = a.signals.DeleteStudy(context.Background(), id)
			}
		}
	}()
	tokens := map[string]string{}
	remaining := uint64(max(readLimit, 0))
	for i, selection := range req.Members {
		sid := selection.StudyID
		token, err := src.TransferToken(ctx, sid)
		if err != nil {
			return nil, err
		}
		tokens[sid] = token
		meta, err := src.GetStudyMetadata(ctx, sid)
		if err != nil {
			return nil, err
		}
		m := Member{Selection: selection, Split: splits[people[i]], Labels: json.RawMessage("[]")}
		m.SubjectID = subjectKey(key, scope, req.Name, people[i])
		if m.SetID != "" {
			m.Labels, err = PublishedLabels(ctx, a.db, src.AnnotationService, scope, sid, m.SetID, m.Revision)
			if err != nil {
				return nil, err
			}
		}
		coverage, err := src.SignalCoverage(ctx, sid)
		if err != nil {
			return nil, err
		}
		for _, ch := range meta.Channels {
			frozen := FrozenChannel{ChannelDef: ch}
			for _, span := range coverage[ch.ChannelID] {
				frozen.End = max(frozen.End, span.End)
				if readLimit > 0 {
					if span.End-span.Start > remaining {
						return nil, storage.LimitExceeded("dataset exceeds query.max_read_samples")
					}
					remaining -= span.End - span.Start
				}
			}
			m.Channels = append(m.Channels, frozen)
		}
		fp, err := application.Fingerprint(ctx, src, sid, nil)
		if err != nil {
			return nil, err
		}
		if fp.TransferToken != token {
			return nil, application.ErrStudyChanged
		}
		if fp.Samples == 0 {
			return nil, storage.Conflict("cannot freeze empty study " + sid)
		}
		m.SignalSHA, m.SourceSHA = fp.SignalSHA256, fp.SourceSHA256
		if signals[m.SignalSHA] != "" || (m.SourceSHA != "" && files[m.SourceSHA] != "") {
			return nil, storage.Conflict("duplicate file or signal in dataset at study " + sid)
		}
		files[m.SourceSHA] = sid
		var archived string
		err = a.db.QueryRowContext(ctx, "SELECT archive_id FROM archived_signals WHERE scope=? AND signal_sha=?", scope, m.SignalSHA).Scan(&archived)
		if errors.Is(err, sql.ErrNoRows) {
			archived = rand.Text()
			if err := a.signals.CreateStudy(ctx, &storage.Study{StudyID: archived, Name: archived, Channels: meta.Channels}); err != nil {
				return nil, err
			}
			staged[m.SignalSHA] = archived
			if err := a.copySignal(ctx, src, archived, fp); err != nil {
				return nil, err
			}
		} else if err != nil {
			return nil, err
		} else if err := a.verifySignal(ctx, archived, fp.SignalSHA256); err != nil {
			return nil, err
		}
		signals[m.SignalSHA] = archived
		dataset.Members = append(dataset.Members, m)
	}
	for study, expected := range tokens {
		current, err := src.TransferToken(ctx, study)
		if err != nil {
			return nil, err
		}
		if current != expected {
			return nil, application.ErrStudyChanged
		}
	}
	manifest, err := json.Marshal(dataset)
	if err != nil {
		return nil, err
	}
	tx, err = a.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	latest, err := checkAssignments(ctx, tx, scope, req.Members)
	if err != nil {
		return nil, err
	}
	if !slices.Equal(people, latest) {
		return nil, storage.Conflict("person assignments changed during freeze")
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO datasets VALUES(?,?,?,?,?,?,?)", dataset.SnapshotID, scope, req.Name, req.Version, operator, dataset.Created, string(manifest)); err != nil {
		return nil, err
	}
	for hash, id := range staged {
		if _, err = tx.ExecContext(ctx, "INSERT INTO archived_signals VALUES(?,?,?)", scope, hash, id); err != nil {
			return nil, err
		}
	}
	for _, m := range dataset.Members {
		if _, err = tx.ExecContext(ctx, "INSERT INTO dataset_members VALUES(?,?,?)", dataset.SnapshotID, m.StudyID, signals[m.SignalSHA]); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	committed = true
	return dataset, nil
}

func subjectKey(key []byte, scope, name, person string) string {
	return hex.EncodeToString(tag(key, "dataset", scope, name, person)[:16])
}

func (a *Archive) copySignal(ctx context.Context, src application.TCPServices, id string, want application.StudyFingerprint) error {
	fp, err := application.Fingerprint(ctx, src, want.StudyID, func(channel uint16, start uint64, batch storage.SampleBatch) error {
		batch.Spans = nil
		n, err := a.signals.WriteContinuousBatch(ctx, id, channel, start, batch)
		if err != nil {
			return err
		}
		if n != batch.Count() {
			return fmt.Errorf("incomplete archive write")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if fp.TransferToken != want.TransferToken || fp.SignalSHA256 != want.SignalSHA256 {
		return application.ErrStudyChanged
	}
	if err = a.signals.FlushMemTable(ctx, id); err != nil {
		return err
	}
	return a.verifySignal(ctx, id, want.SignalSHA256)
}

// A metadata backup and its signal archive may have been restored from
// different points in time. Never publish a reference we cannot verify.
func (a *Archive) verifySignal(ctx context.Context, id, hash string) error {
	check, err := application.Fingerprint(ctx, application.TCPServices{StudyService: a.signals, SignalReadService: a.signals}, id, nil)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return storage.Conflict("archived signal missing, check the platform backup")
		}
		return err
	}
	if check.SignalSHA256 != hash {
		return storage.Conflict("archived signal verification failed")
	}
	return nil
}
