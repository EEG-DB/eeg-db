package db

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/idgen"
	"github.com/eegdb/eegdb/pkg/logging"
)

// ImportEDF imports an EDF file as a new study.
func (db *DB) ImportEDF(filePath string, attrs domain.StudyAttrs) (*domain.Study, error) {
	return db.ImportEDFWithSource(filePath, attrs, nil)
}

// ImportEDFWithSource imports an EDF/BDF file and records source provenance.
func (db *DB) ImportEDFWithSource(filePath string, attrs domain.StudyAttrs, source *domain.SourceFileMetadata) (*domain.Study, error) {
	return db.ImportEDFWithSourceContext(context.Background(), filePath, attrs, source)
}

func (db *DB) ImportEDFWithSourceContext(ctx context.Context, filePath string, attrs domain.StudyAttrs, source *domain.SourceFileMetadata) (*domain.Study, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	db.opMu.RLock()
	defer db.opMu.RUnlock()
	studyID, err := idgen.GenerateStudyID()
	if err != nil {
		return nil, fmt.Errorf("generate study ID: %w", err)
	}
	defer logging.StartTimer(db.logger, "import_edf", "file_path", filePath, "study_id", studyID)()
	db.logger.Info("importing EDF", "file_path", filePath, "study_id", studyID)
	result, err := db.importer.ImportContext(ctx, filePath, studyID, attrs)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		if result != nil && !result.Completed && result.LastRecord > 0 && result.SSTablePath != "" {
			study, jobID, saveErr := db.savePartialImportJob(filePath, studyID, attrs, result)
			if saveErr == nil {
				return study, &domain.ImportIncompleteError{Study: study, JobID: jobID, Cause: err}
			}
		}
		db.logger.Error("import EDF failed", "file_path", filePath, "err", err)
		return nil, fmt.Errorf("import edf: %w", err)
	}
	sourceMeta := db.sourceFileMetadata(filePath, source)
	sourceMeta.Format = result.SourceFileFormat
	var dataSize int64
	if fi, statErr := os.Stat(result.SSTablePath); statErr == nil {
		dataSize = fi.Size()
	}
	study := &domain.Study{
		StudyID: studyID, Name: studyID, PatientID: result.PatientID,
		CreatedAt: time.Now().UTC(), Attributes: attrs, Channels: result.Channels,
		Events: result.Events, DataRecordDurSec: result.DataRecordDurSec,
		RecordStartTime: result.StartTime, SourceFileFormat: result.SourceFileFormat,
		SourceFormatWarning: result.SourceFormatWarning, SourceFile: sourceMeta,
		StartIndex: result.StartIndex, EndIndex: result.EndIndex, NumSamples: result.NumSamples,
		SSTableFiles: []domain.SSTableRef{{
			FilePath: result.SSTablePath, IndexRange: domain.IndexRange{Start: result.StartIndex, End: result.EndIndex},
			NumBlocks: result.NumBlocks, DataSize: dataSize,
		}},
	}
	if err := db.createStudy(study); err != nil {
		_ = os.Remove(result.SSTablePath)
		return nil, fmt.Errorf("create study: %w", err)
	}
	if len(study.Channels) > 0 {
		db.memtables.SetStudyChannels(studyID, study.Channels)
	}
	db.logger.Info("EDF import complete", "study_id", studyID, "channels", result.NumChannels,
		"samples", result.NumSamples, "blocks", result.NumBlocks, "duration", result.Duration)
	db.auditLog.Log("import_edf", studyID, map[string]interface{}{
		"file": filePath, "source_uri": sourceMeta.SourceURI, "original_name": sourceMeta.OriginalName,
		"sha256": sourceMeta.SHA256, "size_bytes": sourceMeta.SizeBytes, "imported_by": sourceMeta.ImportedBy,
		"software_version": sourceMeta.SoftwareVersion, "format": sourceMeta.Format,
		"channels": result.NumChannels, "samples": result.NumSamples,
	})
	return study, nil
}

func (db *DB) sourceFileMetadata(filePath string, source *domain.SourceFileMetadata) *domain.SourceFileMetadata {
	meta := &domain.SourceFileMetadata{}
	if source != nil {
		*meta = *source
	}
	if meta.StoredPath == "" {
		meta.StoredPath = filePath
	}
	if meta.SourceURI == "" {
		meta.SourceURI = filePath
	}
	if meta.OriginalName == "" {
		meta.OriginalName = filepath.Base(filePath)
	}
	if meta.ImportedAt.IsZero() {
		meta.ImportedAt = time.Now().UTC()
	}
	if meta.SoftwareVersion == "" {
		meta.SoftwareVersion = domain.EEGDBVersion
	}
	if fi, err := os.Stat(filePath); err == nil {
		meta.SizeBytes = fi.Size()
		meta.ModifiedAt = fi.ModTime().UTC()
	}
	if meta.SHA256 == "" {
		if sum, err := fileSHA256(filePath); err == nil {
			meta.SHA256 = sum
		}
	}
	return meta
}
