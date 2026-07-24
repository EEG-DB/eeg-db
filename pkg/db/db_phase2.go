package db

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/engine/compaction"
	"github.com/eegdb/eegdb/pkg/ingest"
	"github.com/eegdb/eegdb/pkg/query"
	"github.com/eegdb/eegdb/pkg/sstable"
)

// ImportIncompleteError is returned when EDF import failed but a resume job was saved.
type ImportIncompleteError struct {
	Study *common.Study
	JobID string
	Cause error
}

func (e *ImportIncompleteError) Error() string {
	return fmt.Sprintf("import incomplete (resume_job_id=%s): %v", e.JobID, e.Cause)
}

func (e *ImportIncompleteError) Unwrap() error { return e.Cause }

func (db *DB) savePartialImportJob(filePath, studyID string, attrs common.StudyAttrs, result *ingest.ImportResult) (*common.Study, string, error) {
	study := buildStudyFromImportResult(studyID, attrs, result)
	if err := db.CreateStudy(study); err != nil {
		return nil, "", err
	}
	if len(study.Channels) > 0 {
		db.memtables.SetStudyChannels(studyID, study.Channels)
	}
	jobID, err := common.GenerateStudyID()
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
func (db *DB) QueryChannelFloat32Range(studyID string, channelID uint16, startTime, endTime int64) ([]float32, error) {
	study, err := db.store.Get(studyID)
	if err != nil {
		return nil, err
	}
	sampleRate := 512.0
	for _, ch := range study.Channels {
		if ch.ChannelID == channelID {
			sampleRate = ch.SampleRate
			break
		}
	}
	if sampleRate <= 0 {
		sampleRate = 512
	}
	startIndex := uint64(float64(startTime) * sampleRate / 1e6)
	endIndex := uint64(float64(endTime) * sampleRate / 1e6)
	return db.QueryChannelFloat32ByIndex(studyID, channelID, startIndex, endIndex)
}

// QueryChannelFloat32ByIndex reads float32 samples in [startIndex, endIndex).
func (db *DB) QueryChannelFloat32ByIndex(studyID string, channelID uint16, startIndex, endIndex uint64) ([]float32, error) {
	study, err := db.store.Get(studyID)
	if err != nil {
		return nil, err
	}

	var all []float32
	files := make([]common.SSTableRef, len(study.SSTableFiles))
	copy(files, study.SSTableFiles)
	sortSSTableRefs(files)

	highWater := startIndex
	for _, ref := range files {
		if ref.Tombstone {
			continue
		}
		if ref.IndexRange.End > 0 && ref.IndexRange.End <= highWater {
			continue
		}
		effectiveStart := highWater
		if effectiveStart < startIndex {
			effectiveStart = startIndex
		}
		reader, err := db.openSSTableReader(ref)
		if err != nil {
			continue
		}
		samples, err := reader.ReadChannelFloat32ByIndex(channelID, effectiveStart, endIndex)
		reader.Close()
		if err != nil {
			continue
		}
		all = append(all, samples...)
		if len(samples) > 0 {
			if end := effectiveStart + uint64(len(samples)); end > highWater {
				highWater = end
			}
		}
	}

	mt := db.memtables.GetMemTable(studyID)
	if mt != nil {
		memStart := highWater
		if memStart < startIndex {
			memStart = startIndex
		}
		all = append(all, mt.ReadTypedFloat32Range(channelID, memStart, endIndex)...)
	}
	return all, nil
}

// QueryChannelFloat64Range reads float64 samples in a time range (microseconds).
func (db *DB) QueryChannelFloat64Range(studyID string, channelID uint16, startTime, endTime int64) ([]float64, error) {
	study, err := db.store.Get(studyID)
	if err != nil {
		return nil, err
	}
	sampleRate := 512.0
	for _, ch := range study.Channels {
		if ch.ChannelID == channelID {
			sampleRate = ch.SampleRate
			break
		}
	}
	if sampleRate <= 0 {
		sampleRate = 512
	}
	startIndex := uint64(float64(startTime) * sampleRate / 1e6)
	endIndex := uint64(float64(endTime) * sampleRate / 1e6)
	return db.QueryChannelFloat64ByIndex(studyID, channelID, startIndex, endIndex)
}

// QueryChannelFloat64ByIndex reads float64 samples in [startIndex, endIndex).
func (db *DB) QueryChannelFloat64ByIndex(studyID string, channelID uint16, startIndex, endIndex uint64) ([]float64, error) {
	study, err := db.store.Get(studyID)
	if err != nil {
		return nil, err
	}

	var all []float64
	files := make([]common.SSTableRef, len(study.SSTableFiles))
	copy(files, study.SSTableFiles)
	sortSSTableRefs(files)

	highWater := startIndex
	for _, ref := range files {
		if ref.Tombstone {
			continue
		}
		if ref.IndexRange.End > 0 && ref.IndexRange.End <= highWater {
			continue
		}
		effectiveStart := highWater
		if effectiveStart < startIndex {
			effectiveStart = startIndex
		}
		reader, err := db.openSSTableReader(ref)
		if err != nil {
			continue
		}
		samples, err := reader.ReadChannelFloat64ByIndex(channelID, effectiveStart, endIndex)
		reader.Close()
		if err != nil {
			continue
		}
		all = append(all, samples...)
		if len(samples) > 0 {
			if end := effectiveStart + uint64(len(samples)); end > highWater {
				highWater = end
			}
		}
	}

	mt := db.memtables.GetMemTable(studyID)
	if mt != nil {
		memStart := highWater
		if memStart < startIndex {
			memStart = startIndex
		}
		all = append(all, mt.ReadTypedFloat64Range(channelID, memStart, endIndex)...)
	}
	return all, nil
}

// QueryChannelInt64Range reads int64 samples in a time range (microseconds).
func (db *DB) QueryChannelInt64Range(studyID string, channelID uint16, startTime, endTime int64) ([]int64, error) {
	study, err := db.store.Get(studyID)
	if err != nil {
		return nil, err
	}
	sampleRate := 512.0
	for _, ch := range study.Channels {
		if ch.ChannelID == channelID {
			sampleRate = ch.SampleRate
			break
		}
	}
	if sampleRate <= 0 {
		sampleRate = 512
	}
	startIndex := uint64(float64(startTime) * sampleRate / 1e6)
	endIndex := uint64(float64(endTime) * sampleRate / 1e6)
	return db.QueryChannelInt64ByIndex(studyID, channelID, startIndex, endIndex)
}

// QueryChannelInt64ByIndex reads int64 samples in [startIndex, endIndex).
func (db *DB) QueryChannelInt64ByIndex(studyID string, channelID uint16, startIndex, endIndex uint64) ([]int64, error) {
	study, err := db.store.Get(studyID)
	if err != nil {
		return nil, err
	}

	var all []int64
	files := make([]common.SSTableRef, len(study.SSTableFiles))
	copy(files, study.SSTableFiles)
	sortSSTableRefs(files)

	highWater := startIndex
	for _, ref := range files {
		if ref.Tombstone {
			continue
		}
		if ref.IndexRange.End > 0 && ref.IndexRange.End <= highWater {
			continue
		}
		effectiveStart := highWater
		if effectiveStart < startIndex {
			effectiveStart = startIndex
		}
		reader, err := db.openSSTableReader(ref)
		if err != nil {
			continue
		}
		samples, err := reader.ReadChannelInt64ByIndex(channelID, effectiveStart, endIndex)
		reader.Close()
		if err != nil {
			continue
		}
		all = append(all, samples...)
		if len(samples) > 0 {
			if end := effectiveStart + uint64(len(samples)); end > highWater {
				highWater = end
			}
		}
	}

	mt := db.memtables.GetMemTable(studyID)
	if mt != nil {
		memStart := highWater
		if memStart < startIndex {
			memStart = startIndex
		}
		all = append(all, mt.ReadTypedInt64Range(channelID, memStart, endIndex)...)
	}
	return all, nil
}

// QueryChannelDownsample returns downsampled int16 channel data.
func (db *DB) QueryChannelDownsample(studyID string, channelID uint16, startIndex, endIndex uint64, factor int, method string) ([]int16, float64, error) {
	samples, err := db.QueryChannelByIndex(studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, 0, err
	}
	out, err := query.DownsampleInt16(samples, factor, method)
	if err != nil {
		return nil, 0, err
	}
	study, err := db.store.Get(studyID)
	if err != nil {
		return nil, 0, err
	}
	rate := 512.0
	for _, ch := range study.Channels {
		if ch.ChannelID == channelID {
			rate = ch.SampleRate
			break
		}
	}
	effective := rate / float64(factor)
	return out, effective, nil
}

// AppendEvents merges events into study metadata.
func (db *DB) AppendEvents(studyID string, events []common.Event) error {
	study, err := db.store.Get(studyID)
	if err != nil {
		return err
	}
	events, err = common.ValidateEvents(events)
	if err != nil {
		return err
	}
	study.Events = append(study.Events, events...)
	sort.Slice(study.Events, func(i, j int) bool {
		return study.Events[i].Onset < study.Events[j].Onset
	})
	if err := db.store.Update(study); err != nil {
		return err
	}
	return db.eventIndex.ReplaceStudyEvents(studyID, study.Events)
}

// ReplaceEventsBySource replaces events for a study that match an exact source.
func (db *DB) ReplaceEventsBySource(studyID, source string, events []common.Event) error {
	if source == "" {
		return fmt.Errorf("source is required")
	}
	study, err := db.store.Get(studyID)
	if err != nil {
		return err
	}
	events, err = common.ValidateEvents(events)
	if err != nil {
		return err
	}
	kept := study.Events[:0]
	for _, event := range study.Events {
		if event.Source != source {
			kept = append(kept, event)
		}
	}
	study.Events = append(kept, events...)
	sort.Slice(study.Events, func(i, j int) bool {
		return study.Events[i].Onset < study.Events[j].Onset
	})
	if err := db.store.Update(study); err != nil {
		return err
	}
	return db.eventIndex.ReplaceStudyEvents(studyID, study.Events)
}

// ReplaceEventsBySourceAlgorithm replaces automatic events matching source,
// algorithm, and algorithm_version attributes.
func (db *DB) ReplaceEventsBySourceAlgorithm(studyID, source, algorithm, version string, events []common.Event) error {
	if source == "" || algorithm == "" || version == "" {
		return fmt.Errorf("source, algorithm, and version are required")
	}
	study, err := db.store.Get(studyID)
	if err != nil {
		return err
	}
	events, err = common.ValidateEvents(events)
	if err != nil {
		return err
	}
	kept := study.Events[:0]
	for _, event := range study.Events {
		if event.Source == source && event.Attributes["algorithm"] == algorithm && event.Attributes["algorithm_version"] == version {
			continue
		}
		kept = append(kept, event)
	}
	study.Events = append(kept, events...)
	sort.Slice(study.Events, func(i, j int) bool {
		return study.Events[i].Onset < study.Events[j].Onset
	})
	if err := db.store.Update(study); err != nil {
		return err
	}
	return db.eventIndex.ReplaceStudyEvents(studyID, study.Events)
}

// QueryEvents returns study events matching filter.
func (db *DB) QueryEvents(studyID string, filter common.QueryEventsFilter) ([]common.Event, error) {
	if _, err := db.store.Get(studyID); err != nil {
		return nil, err
	}
	filter.Type = strings.ToLower(strings.TrimSpace(filter.Type))
	filter.TrialID = strings.TrimSpace(filter.TrialID)
	filter.Source = strings.TrimSpace(filter.Source)
	return db.eventIndex.Query(studyID, filter)
}

// CompactStudy merges SSTables for a study: L0→L1 then L1→L2 when each level has ≥2 files.
func (db *DB) CompactStudy(studyID string) error {
	db.opMu.RLock()
	defer db.opMu.RUnlock()

	if err := db.compactStudyAtLevel(studyID, compaction.CompactStudyL0); err != nil {
		return err
	}
	return db.compactStudyAtLevel(studyID, compaction.CompactStudyL1)
}

func (db *DB) compactStudyAtLevel(studyID string, compactFn func(*common.Study, string, eegcodec.BlockCodec) (string, common.SSTableRef, []string, error)) error {
	study, err := db.store.Get(studyID)
	if err != nil {
		return err
	}
	outPath, newRef, removed, err := compactFn(study, filepath.Join(db.dataDir, "sstables"), db.opts.CompactBlockCodec)
	if err != nil {
		return err
	}
	if outPath == "" {
		return nil
	}
	for i := range study.SSTableFiles {
		for _, p := range removed {
			if study.SSTableFiles[i].FilePath == p {
				study.SSTableFiles[i].Tombstone = true
			}
		}
	}
	study.SSTableFiles = append(study.SSTableFiles, newRef)
	refIdx := len(study.SSTableFiles) - 1
	if err := db.maybeOffloadSSTable(studyID, &study.SSTableFiles[refIdx]); err != nil {
		return err
	}
	if err := db.store.Update(study); err != nil {
		return err
	}
	deletedAt := time.Now().UTC()
	for _, p := range removed {
		if err := sstable.MarkTombstone(p); err != nil {
			return fmt.Errorf("tombstone compacted sstable %s: %w", p, err)
		}
		if err := db.store.EnqueueGC(p, deletedAt); err != nil {
			return fmt.Errorf("enqueue compacted sstable gc %s: %w", p, err)
		}
	}
	return nil
}

// ImportEDFResume continues a paused EDF import job.
func (db *DB) ImportEDFResume(jobID string) (*common.Study, error) {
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
		ref := common.SSTableRef{
			FilePath:  result.SSTablePath,
			Level:     0,
			CreatedAt: time.Now().UTC(),
		}
		if fi, statErr := os.Stat(result.SSTablePath); statErr == nil {
			ref.DataSize = fi.Size()
		}
		ref.IndexRange = common.IndexRange{Start: result.StartIndex, End: result.EndIndex}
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
func (db *DB) ImportEDFPartial(filePath string, attrs common.StudyAttrs, maxRecords int) (*common.Study, string, error) {
	db.opMu.RLock()
	defer db.opMu.RUnlock()

	studyID, err := common.GenerateStudyID()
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
	jobID, err := common.GenerateStudyID()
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

func buildStudyFromImportResult(studyID string, attrs common.StudyAttrs, result *ingest.ImportResult) *common.Study {
	var dataSize int64
	if fi, statErr := os.Stat(result.SSTablePath); statErr == nil {
		dataSize = fi.Size()
	}
	return &common.Study{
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
		SSTableFiles: []common.SSTableRef{{
			FilePath:   result.SSTablePath,
			Level:      0,
			CreatedAt:  time.Now().UTC(),
			IndexRange: common.IndexRange{Start: result.StartIndex, End: result.EndIndex},
			NumBlocks:  result.NumBlocks,
			DataSize:   dataSize,
		}},
	}
}
