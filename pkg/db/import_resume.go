package db

import (
	"fmt"
	"os"
	"time"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/idgen"
	"github.com/eegdb/eegdb/pkg/ingest"
)

// ImportIncompleteError is returned when EDF import failed but a resume job was saved.
type ImportIncompleteError struct {
	Study *domain.Study
	JobID string
	Cause error
}

func (e *ImportIncompleteError) Error() string {
	return fmt.Sprintf("import incomplete (resume_job_id=%s): %v", e.JobID, e.Cause)
}

func (e *ImportIncompleteError) Unwrap() error { return e.Cause }

func (db *DB) savePartialImportJob(filePath, studyID string, attrs domain.StudyAttrs, result *ingest.ImportResult) (*domain.Study, string, error) {
	study := buildStudyFromImportResult(studyID, attrs, result)
	if err := db.CreateStudy(study); err != nil {
		return nil, "", err
	}
	if len(study.Channels) > 0 {
		db.memtables.SetStudyChannels(studyID, study.Channels)
	}
	jobID, err := idgen.GenerateStudyID()
	if err != nil {
		return study, "", err
	}
	job := &ingest.ImportJob{
		JobID:       jobID,
		FilePath:    filePath,
		StudyID:     studyID,
		LastRecord:  result.LastRecord,
		SSTablePath: result.SSTablePath,
		Attrs:       attrs,
		CreatedAt:   time.Now().UTC(),
	}
	if err := ingest.SaveImportJob(db.dataDir, job); err != nil {
		return study, "", err
	}
	return study, jobID, nil
}

// QueryChannelFloat32Range reads float32 samples in a time range (microseconds).
func (db *DB) ImportEDFResume(jobID string) (*domain.Study, error) {
	db.opMu.RLock()
	defer db.opMu.RUnlock()

	job, err := ingest.LoadImportJob(db.dataDir, jobID)
	if err != nil {
		return nil, err
	}
	result, err := db.importer.ImportFromRecord(job.FilePath, job.StudyID, job.Attrs, job.LastRecord, job.SSTablePath)
	if err != nil {
		return nil, err
	}
	study, err := db.store.Get(job.StudyID)
	if err != nil {
		return nil, err
	}
	if result.SSTablePath != "" {
		ref := domain.SSTableRef{
			FilePath:  result.SSTablePath,
			Level:     0,
			CreatedAt: time.Now().UTC(),
		}
		if fi, statErr := os.Stat(result.SSTablePath); statErr == nil {
			ref.DataSize = fi.Size()
		}
		ref.IndexRange = domain.IndexRange{Start: result.StartIndex, End: result.EndIndex}
		ref.NumBlocks = result.NumBlocks
		study.SSTableFiles = append(study.SSTableFiles, ref)
	}
	study.Events = append(study.Events, result.Events...)
	if result.EndIndex > study.EndIndex {
		study.EndIndex = result.EndIndex
	}
	if result.Completed {
		study.EndIndex = uint64(result.NumSamples)
	}
	study.NumSamples = result.NumSamples
	if err := db.store.Update(study); err != nil {
		return nil, err
	}
	if len(study.Events) > 0 {
		_ = db.eventIndex.ReplaceStudyEvents(job.StudyID, study.Events)
	}
	if result.Completed {
		_ = ingest.DeleteImportJob(db.dataDir, jobID)
	} else {
		job.LastRecord = result.LastRecord
		job.SSTablePath = result.SSTablePath
		if err := ingest.SaveImportJob(db.dataDir, job); err != nil {
			return study, err
		}
	}
	return study, nil
}

// ImportEDFPartial imports at most maxRecords EDF data records and saves a resume job if incomplete.
func (db *DB) ImportEDFPartial(filePath string, attrs domain.StudyAttrs, maxRecords int) (*domain.Study, string, error) {
	db.opMu.RLock()
	defer db.opMu.RUnlock()

	studyID, err := idgen.GenerateStudyID()
	if err != nil {
		return nil, "", fmt.Errorf("generate study ID: %w", err)
	}
	result, err := db.importer.ImportWithMaxRecords(filePath, studyID, attrs, maxRecords)
	if err != nil {
		return nil, "", err
	}
	study := buildStudyFromImportResult(studyID, attrs, result)
	if err := db.createStudy(study); err != nil {
		_ = os.Remove(result.SSTablePath)
		return nil, "", err
	}
	if len(study.Channels) > 0 {
		db.memtables.SetStudyChannels(studyID, study.Channels)
	}
	if result.Completed {
		return study, "", nil
	}
	jobID, err := idgen.GenerateStudyID()
	if err != nil {
		return study, "", fmt.Errorf("generate job ID: %w", err)
	}
	job := &ingest.ImportJob{
		JobID:       jobID,
		FilePath:    filePath,
		StudyID:     studyID,
		LastRecord:  result.LastRecord,
		SSTablePath: result.SSTablePath,
		Attrs:       attrs,
		CreatedAt:   time.Now().UTC(),
	}
	if err := ingest.SaveImportJob(db.dataDir, job); err != nil {
		return study, "", err
	}
	return study, jobID, nil
}

func buildStudyFromImportResult(studyID string, attrs domain.StudyAttrs, result *ingest.ImportResult) *domain.Study {
	var dataSize int64
	if fi, statErr := os.Stat(result.SSTablePath); statErr == nil {
		dataSize = fi.Size()
	}
	return &domain.Study{
		StudyID:             studyID,
		Name:                studyID,
		PatientID:           result.PatientID,
		CreatedAt:           time.Now().UTC(),
		Attributes:          attrs,
		Channels:            result.Channels,
		Events:              result.Events,
		DataRecordDurSec:    result.DataRecordDurSec,
		RecordStartTime:     result.StartTime,
		SourceFileFormat:    result.SourceFileFormat,
		SourceFormatWarning: result.SourceFormatWarning,
		StartIndex:          result.StartIndex,
		EndIndex:            result.EndIndex,
		NumSamples:          result.NumSamples,
		SSTableFiles: []domain.SSTableRef{{
			FilePath:   result.SSTablePath,
			Level:      0,
			CreatedAt:  time.Now().UTC(),
			IndexRange: domain.IndexRange{Start: result.StartIndex, End: result.EndIndex},
			NumBlocks:  result.NumBlocks,
			DataSize:   dataSize,
		}},
	}
}
