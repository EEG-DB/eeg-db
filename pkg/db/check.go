package db

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/eegdb/eegdb/pkg/sstable"
)

// CheckIssue describes one integrity finding.
type CheckIssue struct {
	Severity string `json:"severity"`
	StudyID  string `json:"study_id,omitempty"`
	FilePath string `json:"file_path,omitempty"`
	Message  string `json:"message"`
}

// CheckResult summarizes a read-only database integrity check.
type CheckResult struct {
	OK                 bool         `json:"ok"`
	Studies            int          `json:"studies"`
	ReferencedSSTables int          `json:"referenced_sstables"`
	CheckedSSTables    int          `json:"checked_sstables"`
	MissingSSTables    int          `json:"missing_sstables"`
	CorruptSSTables    int          `json:"corrupt_sstables"`
	RemoteOnlySSTables int          `json:"remote_only_sstables"`
	OrphanSSTables     int          `json:"orphan_sstables"`
	Issues             []CheckIssue `json:"issues"`
}

// CheckOptions controls integrity check depth.
type CheckOptions struct {
	Quick bool
}

// Check validates metadata references and local SSTable readability.
func (db *DB) Check() (*CheckResult, error) {
	return db.CheckWithOptions(CheckOptions{})
}

// CheckWithOptions validates metadata references and optionally local SSTable readability.
func (db *DB) CheckWithOptions(opts CheckOptions) (*CheckResult, error) {
	res := &CheckResult{OK: true}
	referenced := make(map[string]struct{})

	studies := db.store.GetAll()
	res.Studies = len(studies)

	for _, study := range studies {
		for _, ref := range study.SSTableFiles {
			if ref.Tombstone {
				continue
			}
			res.ReferencedSSTables++
			path := db.resolveSSTablePath(ref.FilePath)
			if path != "" {
				referenced[path] = struct{}{}
			}

			if path == "" {
				res.addIssue("error", study.StudyID, "", "sstable reference has empty file_path")
				res.MissingSSTables++
				continue
			}

			info, err := os.Stat(path)
			if err != nil {
				if ref.RemoteKey != "" {
					res.RemoteOnlySSTables++
					res.addIssue("warning", study.StudyID, path, "sstable is not local but has remote_key")
				} else {
					res.MissingSSTables++
					res.addIssue("error", study.StudyID, path, fmt.Sprintf("sstable missing: %v", err))
				}
				continue
			}
			if ref.DataSize > 0 && info.Size() != ref.DataSize {
				res.addIssue("warning", study.StudyID, path,
					fmt.Sprintf("metadata data_size=%d but file size=%d", ref.DataSize, info.Size()))
			}

			if !opts.Quick {
				r, err := sstable.NewReader(path)
				if err != nil {
					res.CorruptSSTables++
					res.addIssue("error", study.StudyID, path, fmt.Sprintf("sstable unreadable: %v", err))
					continue
				}
				header := r.Header()
				if ref.NumBlocks > 0 && int(header.NumBlocks) != ref.NumBlocks {
					res.addIssue("warning", study.StudyID, path,
						fmt.Sprintf("metadata num_blocks=%d but file header num_blocks=%d", ref.NumBlocks, header.NumBlocks))
				}
				if len(study.Channels) > 0 && int(header.NumChannels) != len(study.Channels) {
					res.addIssue("warning", study.StudyID, path,
						fmt.Sprintf("study channels=%d but file header channels=%d", len(study.Channels), header.NumChannels))
				}
				_ = r.Close()
				res.CheckedSSTables++
			}
		}
	}

	if err := db.findOrphanSSTables(referenced, res); err != nil {
		return nil, err
	}
	res.OK = res.MissingSSTables == 0 && res.CorruptSSTables == 0
	return res, nil
}

func (db *DB) resolveSSTablePath(path string) string {
	if path == "" {
		return ""
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Clean(filepath.Join(db.dataDir, path))
}

func (db *DB) findOrphanSSTables(referenced map[string]struct{}, res *CheckResult) error {
	root := filepath.Join(db.dataDir, "sstables")
	if _, err := os.Stat(root); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".edb" {
			return nil
		}
		clean := filepath.Clean(path)
		if _, ok := referenced[clean]; ok {
			return nil
		}
		res.OrphanSSTables++
		res.addIssue("warning", "", clean, "sstable file is not referenced by any active study")
		return nil
	})
}

func (r *CheckResult) addIssue(severity, studyID, path, message string) {
	if severity == "error" {
		r.OK = false
	}
	r.Issues = append(r.Issues, CheckIssue{
		Severity: severity,
		StudyID:  studyID,
		FilePath: path,
		Message:  message,
	})
}
