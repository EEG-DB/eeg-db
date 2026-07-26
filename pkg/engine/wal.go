package engine

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
	"os"
	"path/filepath"
	"sync"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/logging"
)

var walLogger = logging.L("wal")

// WALRecord is a single write-ahead log record.
// Uses SampleIndex (per-channel, 0-based) instead of Timestamp for positioning.
type WALRecord struct {
	Sequence    uint64
	StudyID     string
	ChannelID   uint16
	SampleIndex uint64 // per-channel sample index (0-based)
	Value       int16
	DataType    uint8
	RawValue    uint64
}

const (
	walRecordHeaderSize = 28               // 8(seq) + 2(ch) + 8(idx) + 2(val) + 4(len) + 4(crc)
	walMaxFileSize      = 64 * 1024 * 1024 // 64MB
)

// WAL manages write-ahead logs per study
type WAL struct {
	basePath string
	mu       sync.Mutex
	files    map[string]*walFile // studyID -> current wal file
	lastSeq  map[string]uint64   // studyID -> last assigned record sequence
}

// NewWAL creates a new WAL manager
func NewWAL(basePath string) (*WAL, error) {
	walLogger.Debug("creating WAL", "base_path", basePath)
	if err := os.MkdirAll(basePath, 0755); err != nil {
		walLogger.Error("create wal dir failed", "base_path", basePath, "err", err)
		return nil, fmt.Errorf("create wal dir: %w", err)
	}
	walLogger.Info("WAL initialized", "base_path", basePath)
	return &WAL{
		basePath: basePath,
		files:    make(map[string]*walFile),
		lastSeq:  make(map[string]uint64),
	}, nil
}

// Write appends a record to the WAL for the given study
func (w *WAL) Write(studyID string, channelID uint16, sampleIndex uint64, value int16) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	wf, ok := w.files[studyID]
	if !ok {
		var err error
		wf, err = w.openWalFile(studyID)
		if err != nil {
			walLogger.Error("open wal file failed", "study_id", studyID, "err", err)
			return err
		}
		w.files[studyID] = wf
		walLogger.Debug("opened new wal file", "study_id", studyID)
	}

	rec := WALRecord{
		Sequence:    w.bumpSequenceLocked(studyID),
		StudyID:     studyID,
		ChannelID:   channelID,
		SampleIndex: sampleIndex,
		Value:       value,
		DataType:    common.DataTypeADC_RAW_INT16,
		RawValue:    uint64(uint16(value)),
	}

	if err := wf.write(rec); err != nil {
		walLogger.Error("write wal record failed", "study_id", studyID, "err", err)
		return err
	}

	return nil
}

// WriteBatch writes multiple records efficiently
func (w *WAL) WriteBatch(studyID string, channelID uint16, sampleIndices []uint64, values []int16) error {
	if len(sampleIndices) != len(values) {
		return fmt.Errorf("sampleIndices and values length mismatch")
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	wf, ok := w.files[studyID]
	if !ok {
		var err error
		wf, err = w.openWalFile(studyID)
		if err != nil {
			walLogger.Error("open wal file failed", "study_id", studyID, "err", err)
			return err
		}
		w.files[studyID] = wf
	}

	for i := range sampleIndices {
		rec := WALRecord{
			Sequence:    w.bumpSequenceLocked(studyID),
			StudyID:     studyID,
			ChannelID:   channelID,
			SampleIndex: sampleIndices[i],
			Value:       values[i],
			DataType:    common.DataTypeADC_RAW_INT16,
			RawValue:    uint64(uint16(values[i])),
		}
		if err := wf.write(rec); err != nil {
			walLogger.Error("write batch wal record failed", "study_id", studyID, "err", err)
			return err
		}
	}

	walLogger.Debug("wrote batch records", "count", len(sampleIndices), "study_id", studyID)
	return nil
}

// WriteTypedBatch writes typed contiguous records to the WAL.
func (w *WAL) WriteTypedBatch(studyID string, channelID uint16, startIndex uint64, dataType uint8, data interface{}) error {
	values, err := typedValuesToRaw(dataType, data)
	if err != nil {
		return err
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	wf, ok := w.files[studyID]
	if !ok {
		var err error
		wf, err = w.openWalFile(studyID)
		if err != nil {
			walLogger.Error("open wal file failed", "study_id", studyID, "err", err)
			return err
		}
		w.files[studyID] = wf
	}

	for i, raw := range values {
		rec := WALRecord{
			Sequence:    w.bumpSequenceLocked(studyID),
			StudyID:     studyID,
			ChannelID:   channelID,
			SampleIndex: startIndex + uint64(i),
			DataType:    dataType,
			RawValue:    raw,
		}
		if dataType == common.DataTypeADC_RAW_INT16 {
			rec.Value = int16(uint16(raw))
		}
		if err := wf.write(rec); err != nil {
			walLogger.Error("write typed wal record failed", "study_id", studyID, "err", err)
			return err
		}
	}

	walLogger.Debug("wrote typed batch records", "count", len(values), "study_id", studyID, "data_type", dataType)
	return nil
}

// Sync forces WAL data to disk for a study
func (w *WAL) Sync(studyID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if wf, ok := w.files[studyID]; ok {
		return wf.sync()
	}
	return nil
}

// Recover reads WAL records for a study that are newer than the last checkpoint.
func (w *WAL) Recover(studyID string) ([]WALRecord, error) {
	defer logging.StartTimer(walLogger, "recover", "study_id", studyID)()
	walLogger.Info("recovering WAL", "study_id", studyID)
	studyDir := filepath.Join(w.basePath, studyID)
	entries, err := os.ReadDir(studyDir)
	if err != nil {
		if os.IsNotExist(err) {
			walLogger.Debug("no wal dir", "study_id", studyID)
			return nil, nil
		}
		walLogger.Error("read wal dir failed", "study_id", studyID, "err", err)
		return nil, fmt.Errorf("read wal dir: %w", err)
	}

	checkpointSeq := readCheckpoint(studyDir)
	var records []WALRecord
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".wal" {
			continue
		}
		path := filepath.Join(studyDir, entry.Name())
		recs, err := w.readWalFile(path)
		if err != nil {
			walLogger.Warn("read wal file failed", "path", path, "err", err)
			return nil, fmt.Errorf("read wal file %s: %w", path, err)
		}
		for _, rec := range recs {
			if rec.Sequence > checkpointSeq {
				records = append(records, rec)
			}
		}
	}

	walLogger.Info("recovered WAL records", "records", len(records), "study_id", studyID, "checkpoint_seq", checkpointSeq)
	return records, nil
}

// Close closes all WAL files
func (w *WAL) Close() error {
	walLogger.Info("closing WAL")
	w.mu.Lock()
	defer w.mu.Unlock()

	var lastErr error
	for studyID, wf := range w.files {
		if err := wf.close(); err != nil {
			walLogger.Warn("close wal file failed", "study_id", studyID, "err", err)
			lastErr = err
		}
	}
	walLogger.Info("WAL closed", "files", len(w.files))
	return lastErr
}

// RemoveStudy deletes all WAL segments and checkpoint data for a study.
// Call after the memtable is flushed (or dropped) when deleting a study.
func (w *WAL) RemoveStudy(studyID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	walLogger.Info("removing WAL for study", "study_id", studyID)
	if wf, ok := w.files[studyID]; ok {
		if err := wf.close(); err != nil {
			walLogger.Warn("close wal file failed", "study_id", studyID, "err", err)
		}
		delete(w.files, studyID)
	}
	delete(w.lastSeq, studyID)

	studyDir := filepath.Join(w.basePath, studyID)
	if err := os.RemoveAll(studyDir); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove wal dir: %w", err)
	}
	return nil
}

func (w *WAL) openWalFile(studyID string) (*walFile, error) {
	studyDir := filepath.Join(w.basePath, studyID)
	if err := os.MkdirAll(studyDir, 0755); err != nil {
		return nil, fmt.Errorf("create study wal dir: %w", err)
	}

	// Find next sequence number
	entries, _ := os.ReadDir(studyDir)
	seq := 1
	for _, entry := range entries {
		if !entry.IsDir() && filepath.Ext(entry.Name()) == ".wal" {
			seq++
		}
	}

	filename := filepath.Join(studyDir, fmt.Sprintf("%06d.wal", seq))
	file, err := os.Create(filename)
	if err != nil {
		return nil, fmt.Errorf("create wal file: %w", err)
	}

	return &walFile{
		file:    file,
		writer:  bufio.NewWriter(file),
		studyID: studyID,
	}, nil
}

func (w *WAL) readWalFile(path string) ([]WALRecord, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var records []WALRecord
	reader := bufio.NewReader(file)

	for {
		// Read record length (4 bytes)
		lenBuf := make([]byte, 4)
		if _, err := reader.Read(lenBuf); err != nil {
			break // EOF or error, stop reading
		}
		recLen := binary.LittleEndian.Uint32(lenBuf)
		if recLen < walRecordHeaderSize || recLen > 1024 {
			// Corrupted record, skip
			break
		}

		// Read record data
		data := make([]byte, recLen)
		copy(data[0:4], lenBuf)
		if _, err := reader.Read(data[4:]); err != nil {
			break
		}

		// Parse record
		rec, err := parseWALRecord(data)
		if err != nil {
			// Skip corrupted record but continue
			continue
		}

		records = append(records, rec)
	}

	return records, nil
}

// walFile represents a single WAL file
type walFile struct {
	file    *os.File
	writer  *bufio.Writer
	studyID string
	mu      sync.Mutex
}

func (wf *walFile) write(rec WALRecord) error {
	wf.mu.Lock()
	defer wf.mu.Unlock()

	data := serializeWALRecord(rec)

	if _, err := wf.writer.Write(data); err != nil {
		return fmt.Errorf("write wal record: %w", err)
	}

	return nil
}

func (wf *walFile) sync() error {
	wf.mu.Lock()
	defer wf.mu.Unlock()

	if err := wf.writer.Flush(); err != nil {
		return err
	}
	return wf.file.Sync()
}

func (wf *walFile) close() error {
	wf.mu.Lock()
	defer wf.mu.Unlock()

	if err := wf.writer.Flush(); err != nil {
		return err
	}
	if err := wf.file.Sync(); err != nil {
		return err
	}
	return wf.file.Close()
}

func serializeWALRecord(rec WALRecord) []byte {
	if rec.DataType != 0 && rec.DataType != common.DataTypeADC_RAW_INT16 {
		return serializeTypedWALRecord(rec)
	}
	studyIDBytes := []byte(rec.StudyID)
	// recLen = total record size including the 4-byte length prefix
	recLen := uint32(4 + 8 + 2 + 8 + 2 + 4 + len(studyIDBytes) + 4) // len + seq + ch + idx + val + studyIDLen + studyID + crc

	buf := make([]byte, recLen)
	binary.LittleEndian.PutUint32(buf[0:4], recLen)
	binary.LittleEndian.PutUint64(buf[4:12], rec.Sequence)
	binary.LittleEndian.PutUint16(buf[12:14], rec.ChannelID)
	binary.LittleEndian.PutUint64(buf[14:22], rec.SampleIndex)
	binary.LittleEndian.PutUint16(buf[22:24], uint16(rec.Value))
	binary.LittleEndian.PutUint32(buf[24:28], uint32(len(studyIDBytes)))
	copy(buf[28:28+len(studyIDBytes)], studyIDBytes)

	crcEnd := 28 + len(studyIDBytes)
	binary.LittleEndian.PutUint32(buf[crcEnd:], walChecksum(buf[:crcEnd]))

	return buf
}

func serializeTypedWALRecord(rec WALRecord) []byte {
	studyIDBytes := []byte(rec.StudyID)
	recLen := uint32(4 + 8 + 2 + 8 + 1 + 8 + 4 + len(studyIDBytes) + 4)

	buf := make([]byte, recLen)
	binary.LittleEndian.PutUint32(buf[0:4], recLen)
	binary.LittleEndian.PutUint64(buf[4:12], rec.Sequence)
	binary.LittleEndian.PutUint16(buf[12:14], rec.ChannelID)
	binary.LittleEndian.PutUint64(buf[14:22], rec.SampleIndex)
	buf[22] = rec.DataType
	binary.LittleEndian.PutUint64(buf[23:31], rec.RawValue)
	binary.LittleEndian.PutUint32(buf[31:35], uint32(len(studyIDBytes)))
	copy(buf[35:35+len(studyIDBytes)], studyIDBytes)

	crcEnd := 35 + len(studyIDBytes)
	binary.LittleEndian.PutUint32(buf[crcEnd:], walChecksum(buf[:crcEnd]))

	return buf
}

func parseWALRecord(data []byte) (WALRecord, error) {
	if len(data) < walRecordHeaderSize {
		return WALRecord{}, fmt.Errorf("record too short")
	}

	recLen := binary.LittleEndian.Uint32(data[0:4])
	if uint32(len(data)) < recLen {
		return WALRecord{}, fmt.Errorf("incomplete record")
	}

	seq := binary.LittleEndian.Uint64(data[4:12])
	chID := binary.LittleEndian.Uint16(data[12:14])
	idx := binary.LittleEndian.Uint64(data[14:22])
	val := int16(binary.LittleEndian.Uint16(data[22:24]))
	studyLen := binary.LittleEndian.Uint32(data[24:28])

	if uint32(len(data)) >= 28+studyLen+4 && recLen == 28+studyLen+4 {
		checksumEnd := 28 + int(studyLen)
		if err := validateWALChecksum(data[:checksumEnd], binary.LittleEndian.Uint32(data[checksumEnd:checksumEnd+4])); err != nil {
			return WALRecord{}, err
		}
		studyID := string(data[28 : 28+studyLen])
		return WALRecord{
			Sequence:    seq,
			StudyID:     studyID,
			ChannelID:   chID,
			SampleIndex: idx,
			Value:       val,
			DataType:    common.DataTypeADC_RAW_INT16,
			RawValue:    uint64(uint16(val)),
		}, nil
	}

	if len(data) < 35 {
		return WALRecord{}, fmt.Errorf("typed record too short")
	}
	dataType := data[22]
	raw := binary.LittleEndian.Uint64(data[23:31])
	typedStudyLen := binary.LittleEndian.Uint32(data[31:35])
	if uint32(len(data)) < 35+typedStudyLen+4 || recLen != 35+typedStudyLen+4 {
		return WALRecord{}, fmt.Errorf("incomplete typed study ID")
	}
	checksumEnd := 35 + int(typedStudyLen)
	if err := validateWALChecksum(data[:checksumEnd], binary.LittleEndian.Uint32(data[checksumEnd:checksumEnd+4])); err != nil {
		return WALRecord{}, err
	}
	studyID := string(data[35 : 35+typedStudyLen])
	rec := WALRecord{
		Sequence:    seq,
		StudyID:     studyID,
		ChannelID:   chID,
		SampleIndex: idx,
		DataType:    dataType,
		RawValue:    raw,
	}
	if dataType == common.DataTypeADC_RAW_INT16 {
		rec.Value = int16(uint16(raw))
	}
	return rec, nil
}

func walChecksum(data []byte) uint32 {
	return crc32.ChecksumIEEE(data)
}

func validateWALChecksum(data []byte, got uint32) error {
	if walChecksum(data) == got {
		return nil
	}
	if legacyWALChecksum(data) == got {
		return nil
	}
	return fmt.Errorf("wal checksum mismatch")
}

func legacyWALChecksum(data []byte) uint32 {
	var sum uint32
	for _, b := range data {
		sum += uint32(b)
	}
	return sum
}

func typedValuesToRaw(dataType uint8, data interface{}) ([]uint64, error) {
	switch dataType {
	case common.DataTypeADC_RAW_INT16:
		v, ok := data.([]int16)
		if !ok {
			return nil, fmt.Errorf("expected []int16")
		}
		out := make([]uint64, len(v))
		for i, x := range v {
			out[i] = uint64(uint16(x))
		}
		return out, nil
	case common.DataTypeADC_RAW_INT24:
		v, ok := data.([]int32)
		if !ok {
			return nil, fmt.Errorf("expected []int32")
		}
		out := make([]uint64, len(v))
		for i, x := range v {
			out[i] = uint64(uint32(x))
		}
		return out, nil
	case common.DataTypeFLOAT32:
		v, ok := data.([]float32)
		if !ok {
			return nil, fmt.Errorf("expected []float32")
		}
		out := make([]uint64, len(v))
		for i, x := range v {
			out[i] = uint64(math.Float32bits(x))
		}
		return out, nil
	case common.DataTypeFLOAT64:
		v, ok := data.([]float64)
		if !ok {
			return nil, fmt.Errorf("expected []float64")
		}
		out := make([]uint64, len(v))
		for i, x := range v {
			out[i] = math.Float64bits(x)
		}
		return out, nil
	case common.DataTypeINT64:
		v, ok := data.([]int64)
		if !ok {
			return nil, fmt.Errorf("expected []int64")
		}
		out := make([]uint64, len(v))
		for i, x := range v {
			out[i] = uint64(x)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported typed data type: %d", dataType)
	}
}

// Checkpoint persists flushed data by recording the max WAL sequence and removing old WAL files.
func (w *WAL) Checkpoint(studyID string) error {
	defer logging.StartTimer(walLogger, "checkpoint", "study_id", studyID)()
	w.mu.Lock()
	defer w.mu.Unlock()

	walLogger.Info("checkpointing WAL", "study_id", studyID)
	studyDir := filepath.Join(w.basePath, studyID)
	if err := os.MkdirAll(studyDir, 0755); err != nil {
		return fmt.Errorf("create study wal dir: %w", err)
	}

	if wf, ok := w.files[studyID]; ok {
		if err := wf.sync(); err != nil {
			return fmt.Errorf("sync wal before checkpoint: %w", err)
		}
	}

	maxSeq, err := w.maxSequenceLocked(studyID)
	if err != nil {
		return err
	}
	if wf, ok := w.files[studyID]; ok {
		if err := wf.close(); err != nil {
			return fmt.Errorf("close active wal before checkpoint: %w", err)
		}
		delete(w.files, studyID)
	}
	if err := writeCheckpoint(studyDir, maxSeq); err != nil {
		return err
	}

	entries, err := os.ReadDir(studyDir)
	if err != nil {
		return err
	}

	deleted := 0
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".wal" {
			continue
		}
		path := filepath.Join(studyDir, entry.Name())
		if err := os.Remove(path); err != nil {
			walLogger.Warn("remove wal file failed", "path", path, "err", err)
			continue
		}
		deleted++
	}

	w.lastSeq[studyID] = maxSeq

	walLogger.Info("checkpoint complete", "study_id", studyID, "seq", maxSeq, "removed_files", deleted)
	return nil
}

// bumpSequenceLocked returns the next monotonic WAL sequence for a study.
// Must be called with w.mu held.
func (w *WAL) bumpSequenceLocked(studyID string) uint64 {
	if _, ok := w.lastSeq[studyID]; !ok {
		maxSeq, err := w.maxSequenceLocked(studyID)
		if err != nil {
			maxSeq = readCheckpoint(filepath.Join(w.basePath, studyID))
		}
		w.lastSeq[studyID] = maxSeq
	}
	w.lastSeq[studyID]++
	return w.lastSeq[studyID]
}

func (w *WAL) maxSequenceLocked(studyID string) (uint64, error) {
	studyDir := filepath.Join(w.basePath, studyID)
	entries, err := os.ReadDir(studyDir)
	if err != nil {
		if os.IsNotExist(err) {
			return readCheckpoint(studyDir), nil
		}
		return 0, err
	}

	maxSeq := readCheckpoint(studyDir)
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".wal" {
			continue
		}
		path := filepath.Join(studyDir, entry.Name())
		recs, err := w.readWalFile(path)
		if err != nil {
			return 0, fmt.Errorf("read wal file %s: %w", path, err)
		}
		for _, rec := range recs {
			if rec.Sequence > maxSeq {
				maxSeq = rec.Sequence
			}
		}
	}
	return maxSeq, nil
}

func checkpointPath(studyDir string) string {
	return filepath.Join(studyDir, "checkpoint")
}

func readCheckpoint(studyDir string) uint64 {
	data, err := os.ReadFile(checkpointPath(studyDir))
	if err != nil || len(data) < 8 {
		return 0
	}
	return binary.LittleEndian.Uint64(data[:8])
}

func writeCheckpoint(studyDir string, seq uint64) error {
	buf := make([]byte, 8)
	binary.LittleEndian.PutUint64(buf, seq)
	tmp := checkpointPath(studyDir) + ".tmp"
	if err := os.WriteFile(tmp, buf, 0644); err != nil {
		return fmt.Errorf("write checkpoint tmp: %w", err)
	}
	if err := os.Rename(tmp, checkpointPath(studyDir)); err != nil {
		return fmt.Errorf("rename checkpoint: %w", err)
	}
	return nil
}
