package ingest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/eegdb/eegdb/pkg/domain"
)

// ImportJob tracks a resumable EDF import.
type ImportJob struct {
	JobID       string            `json:"job_id"`
	FilePath    string            `json:"file_path"`
	StudyID     string            `json:"study_id"`
	LastRecord  int               `json:"last_record"`
	SSTablePath string            `json:"sstable_path,omitempty"`
	Attrs       domain.StudyAttrs `json:"attrs"`
	CreatedAt   time.Time         `json:"created_at"`
}

func importJobsDir(dataDir string) string {
	return filepath.Join(dataDir, "import_jobs")
}

// SaveImportJob persists an import job to disk.
func SaveImportJob(dataDir string, job *ImportJob) error {
	if err := os.MkdirAll(importJobsDir(dataDir), 0755); err != nil {
		return err
	}
	path := filepath.Join(importJobsDir(dataDir), job.JobID+".json")
	data, err := json.MarshalIndent(job, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

// LoadImportJob loads a persisted import job.
func LoadImportJob(dataDir, jobID string) (*ImportJob, error) {
	path := filepath.Join(importJobsDir(dataDir), jobID+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("load import job: %w", err)
	}
	var job ImportJob
	if err := json.Unmarshal(data, &job); err != nil {
		return nil, fmt.Errorf("parse import job: %w", err)
	}
	return &job, nil
}

// DeleteImportJob removes a completed import job file.
func DeleteImportJob(dataDir, jobID string) error {
	path := filepath.Join(importJobsDir(dataDir), jobID+".json")
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
