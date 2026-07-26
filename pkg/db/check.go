package db

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/sstable"
)

type CheckIssue = application.CheckIssue
type CheckResult = application.CheckResult
type CheckOptions = application.CheckOptions

// Check validates metadata references and local SSTable readability.
func (db *DB) Check() (*CheckResult, error) {
	return db.CheckWithOptions(CheckOptions{})
}

// CheckWithOptions validates metadata references and optionally local SSTable readability.
func (db *DB) CheckWithOptions(opts CheckOptions) (*CheckResult, error) {
	return db.CheckWithOptionsContext(context.Background(), opts)
}

// CheckWithOptionsContext validates metadata and honors cancellation between files.
func (db *DB) CheckWithOptionsContext(ctx context.Context, opts CheckOptions) (*CheckResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	res := &CheckResult{OK: true}
	referenced := make(map[string]struct{})

	studies := db.store.GetAll()
	res.Studies = len(studies)

	for _, study := range studies {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		db.checkStudyMetadata(study, res)
		var activeRefs []domain.SSTableRef
		for _, ref := range study.SSTableFiles {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if ref.Tombstone {
				continue
			}
			activeRefs = append(activeRefs, ref)
			db.checkSSTableRefMetadata(study.StudyID, ref, res)
			res.ReferencedSSTables++
			path := db.resolveSSTablePath(ref.FilePath)
			if path != "" {
				referenced[path] = struct{}{}
			}

			if path == "" {
				res.AddIssue("error", study.StudyID, "", "sstable reference has empty file_path")
				res.MissingSSTables++
				continue
			}

			info, err := os.Stat(path)
			if err != nil {
				if ref.RemoteKey != "" {
					res.RemoteOnlySSTables++
					res.AddIssue("warning", study.StudyID, path, "sstable is not local but has remote_key")
				} else {
					res.MissingSSTables++
					res.AddIssue("error", study.StudyID, path, fmt.Sprintf("sstable missing: %v", err))
				}
				continue
			}
			if ref.DataSize > 0 && info.Size() != ref.DataSize {
				res.AddIssue("warning", study.StudyID, path,
					fmt.Sprintf("metadata data_size=%d but file size=%d", ref.DataSize, info.Size()))
			}

			if !opts.Quick {
				r, err := sstable.NewReader(path)
				if err != nil {
					res.CorruptSSTables++
					res.AddIssue("error", study.StudyID, path, fmt.Sprintf("sstable unreadable: %v", err))
					continue
				}
				header := r.Header()
				if ref.NumBlocks > 0 && int(header.NumBlocks) != ref.NumBlocks {
					res.AddIssue("warning", study.StudyID, path,
						fmt.Sprintf("metadata num_blocks=%d but file header num_blocks=%d", ref.NumBlocks, header.NumBlocks))
				}
				if len(study.Channels) > 0 && int(header.NumChannels) != len(study.Channels) {
					res.IndexRangeMismatches++
					res.AddIssue("warning", study.StudyID, path,
						fmt.Sprintf("study channels=%d but file header channels=%d", len(study.Channels), header.NumChannels))
				}
				db.checkSSTableHeader(study.StudyID, path, ref, header, res)
				db.checkSSTableBlocks(study.StudyID, path, r, res)
				_ = r.Close()
				res.CheckedSSTables++
			}
		}
		db.checkStudySSTableCoverage(study, activeRefs, res)
	}

	if err := db.findOrphanSSTables(referenced, res); err != nil {
		return nil, err
	}
	res.OK = res.OK && res.MissingSSTables == 0 && res.CorruptSSTables == 0
	return res, nil
}

func (db *DB) checkStudyMetadata(study *domain.Study, res *CheckResult) {
	if study.StudyID == "" {
		res.InvalidStudies++
		res.AddIssue("error", "", "", "study has empty study_id")
	}
	if study.EndIndex < study.StartIndex {
		res.InvalidStudies++
		res.AddIssue("error", study.StudyID, "", fmt.Sprintf("study end_index=%d before start_index=%d", study.EndIndex, study.StartIndex))
	}
	if study.EndIndex > study.StartIndex {
		expected := int64(study.EndIndex - study.StartIndex)
		if study.NumSamples > 0 && study.NumSamples != expected {
			res.IndexRangeMismatches++
			res.AddIssue("warning", study.StudyID, "", fmt.Sprintf("study num_samples=%d but index span=%d", study.NumSamples, expected))
		}
	}
	seen := make(map[uint16]struct{}, len(study.Channels))
	for _, channel := range study.Channels {
		if _, ok := seen[channel.ChannelID]; ok {
			res.InvalidChannels++
			res.AddIssue("error", study.StudyID, "", fmt.Sprintf("duplicate channel_id=%d", channel.ChannelID))
		}
		seen[channel.ChannelID] = struct{}{}
		if channel.SampleRate <= 0 {
			res.InvalidChannels++
			res.AddIssue("error", study.StudyID, "", fmt.Sprintf("channel %d sample_rate must be > 0", channel.ChannelID))
		}
		if channel.DataType == 0 {
			res.InvalidChannels++
			res.AddIssue("warning", study.StudyID, "", fmt.Sprintf("channel %d data_type is unset", channel.ChannelID))
		}
		if channel.DigitalMax != 0 || channel.DigitalMin != 0 {
			if channel.DigitalMax <= channel.DigitalMin {
				res.InvalidChannels++
				res.AddIssue("error", study.StudyID, "", fmt.Sprintf("channel %d digital_max must be > digital_min", channel.ChannelID))
			}
		}
		if channel.PhysicalMax != 0 || channel.PhysicalMin != 0 {
			if channel.PhysicalMax <= channel.PhysicalMin {
				res.InvalidChannels++
				res.AddIssue("error", study.StudyID, "", fmt.Sprintf("channel %d physical_max must be > physical_min", channel.ChannelID))
			}
		}
	}
}

func (db *DB) checkSSTableRefMetadata(studyID string, ref domain.SSTableRef, res *CheckResult) {
	if ref.IndexRange.End != 0 && ref.IndexRange.End <= ref.IndexRange.Start {
		res.IndexRangeMismatches++
		res.AddIssue("error", studyID, ref.FilePath, fmt.Sprintf("sstable ref index range is invalid: [%d,%d)", ref.IndexRange.Start, ref.IndexRange.End))
	}
	if ref.NumBlocks < 0 {
		res.AddIssue("error", studyID, ref.FilePath, fmt.Sprintf("sstable ref num_blocks=%d is invalid", ref.NumBlocks))
	}
	if ref.DataSize < 0 {
		res.AddIssue("error", studyID, ref.FilePath, fmt.Sprintf("sstable ref data_size=%d is invalid", ref.DataSize))
	}
}

func (db *DB) checkSSTableHeader(studyID, path string, ref domain.SSTableRef, header sstable.FileHeader, res *CheckResult) {
	if header.NumBlocks > 0 && header.MaxIndex <= header.MinIndex {
		res.IndexRangeMismatches++
		res.AddIssue("error", studyID, path, fmt.Sprintf("sstable header index range is invalid: [%d,%d)", header.MinIndex, header.MaxIndex))
	}
	if ref.IndexRange.End > 0 {
		if ref.IndexRange.Start != header.MinIndex || ref.IndexRange.End != header.MaxIndex {
			res.IndexRangeMismatches++
			res.AddIssue("warning", studyID, path,
				fmt.Sprintf("metadata index_range=[%d,%d) but file header=[%d,%d)", ref.IndexRange.Start, ref.IndexRange.End, header.MinIndex, header.MaxIndex))
		}
	}
}

func (db *DB) checkSSTableBlocks(studyID, path string, r *sstable.Reader, res *CheckResult) {
	entries := r.BlockIndexEntries()
	res.CheckedBlocks += len(entries)
	if checked, err := r.VerifyBlockCRCs(); err != nil {
		res.CorruptSSTables++
		res.AddIssue("error", studyID, path, fmt.Sprintf("sstable block checksum failed after %d block(s): %v", checked, err))
	} else {
		res.VerifiedChecksumBlocks += checked
	}
	for i, entry := range entries {
		if entry.MaxIndex <= entry.MinIndex {
			res.IndexRangeMismatches++
			res.AddIssue("error", studyID, path, fmt.Sprintf("block %d has invalid index range [%d,%d)", i, entry.MinIndex, entry.MaxIndex))
			continue
		}
		if i == 0 {
			continue
		}
		prev := entries[i-1]
		if entry.MinIndex < prev.MaxIndex {
			res.BlockIndexOverlaps++
			res.AddIssue("warning", studyID, path, fmt.Sprintf("block %d overlaps previous block: prev_end=%d start=%d", i, prev.MaxIndex, entry.MinIndex))
		} else if entry.MinIndex > prev.MaxIndex {
			res.BlockIndexGaps++
			res.AddIssue("warning", studyID, path, fmt.Sprintf("block %d has index gap from previous block: prev_end=%d start=%d", i, prev.MaxIndex, entry.MinIndex))
		}
	}
}

func (db *DB) checkStudySSTableCoverage(study *domain.Study, refs []domain.SSTableRef, res *CheckResult) {
	if len(refs) == 0 {
		if study.EndIndex > study.StartIndex || study.NumSamples > 0 {
			res.IndexRangeMismatches++
			res.AddIssue("warning", study.StudyID, "", "study has sample range metadata but no active sstable refs")
		}
		return
	}
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].IndexRange.Start == refs[j].IndexRange.Start {
			return refs[i].IndexRange.End < refs[j].IndexRange.End
		}
		return refs[i].IndexRange.Start < refs[j].IndexRange.Start
	})
	var minStart, maxEnd uint64
	for i, ref := range refs {
		if ref.IndexRange.End == 0 && ref.IndexRange.Start == 0 {
			continue
		}
		if i == 0 || ref.IndexRange.Start < minStart {
			minStart = ref.IndexRange.Start
		}
		if ref.IndexRange.End > maxEnd {
			maxEnd = ref.IndexRange.End
		}
	}
	if maxEnd == 0 {
		return
	}
	if study.StartIndex != minStart {
		res.IndexRangeMismatches++
		res.AddIssue("warning", study.StudyID, "", fmt.Sprintf("study start_index=%d but sstable coverage starts at %d", study.StartIndex, minStart))
	}
	if study.EndIndex != 0 && study.EndIndex != maxEnd {
		res.IndexRangeMismatches++
		res.AddIssue("warning", study.StudyID, "", fmt.Sprintf("study end_index=%d but sstable coverage ends at %d", study.EndIndex, maxEnd))
	}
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
		res.AddIssue("warning", "", clean, "sstable file is not referenced by any active study")
		return nil
	})
}
