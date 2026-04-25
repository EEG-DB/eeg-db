package engine

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
)

var walLogger = common.NewDefaultLogger("wal")

// WALRecord is a single write-ahead log record.
// Uses SampleIndex (per-channel, 0-based) instead of Timestamp for positioning.
type WALRecord struct {
	Sequence    uint64
	StudyID     string
	ChannelID   uint16
	SampleIndex uint64 // per-channel sample index (0-based)
	Value       int16
}

const (
	walRecordHeaderSize = 28 // 8(seq) + 2(ch) + 8(idx) + 2(val) + 4(len) + 4(crc)
	walMaxFileSize      = 64 * 1024 * 1024 // 64MB
)

// WAL manages write-ahead logs per study
type WAL struct {
	basePath string
	mu       sync.Mutex
	files    map[string]*walFile // studyID -> current wal file
}

// NewWAL creates a new WAL manager
func NewWAL(basePath string) (*WAL, error) {
	walLogger.Debugf("creating WAL at %s", basePath)
	if err := os.MkdirAll(basePath, 0755); err != nil {
		walLogger.Errorf("create wal dir %s failed: %v", basePath, err)
		return nil, fmt.Errorf("create wal dir: %w", err)
	}
	walLogger.Infof("WAL initialized at %s", basePath)
	return &WAL{
		basePath: basePath,
		files:    make(map[string]*walFile),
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
			walLogger.Errorf("open wal file for study %s failed: %v", studyID, err)
			return err
		}
		w.files[studyID] = wf
		walLogger.Debugf("opened new wal file for study %s", studyID)
	}

	rec := WALRecord{
		Sequence:    wf.nextSeq(),
		StudyID:     studyID,
		ChannelID:   channelID,
		SampleIndex: sampleIndex,
		Value:       value,
	}

	if err := wf.write(rec); err != nil {
		walLogger.Errorf("write wal record for study %s failed: %v", studyID, err)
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
			walLogger.Errorf("open wal file for study %s failed: %v", studyID, err)
			return err
		}
		w.files[studyID] = wf
	}

	for i := range sampleIndices {
		rec := WALRecord{
			Sequence:    wf.nextSeq(),
			StudyID:     studyID,
			ChannelID:   channelID,
			SampleIndex: sampleIndices[i],
			Value:       values[i],
		}
		if err := wf.write(rec); err != nil {
			walLogger.Errorf("write batch wal record for study %s failed: %v", studyID, err)
			return err
		}
	}

	walLogger.Debugf("wrote batch of %d records for study %s", len(sampleIndices), studyID)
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

// Recover reads all WAL records for a study since the last checkpoint
func (w *WAL) Recover(studyID string) ([]WALRecord, error) {
	walLogger.Infof("recovering WAL for study %s", studyID)
	studyDir := filepath.Join(w.basePath, studyID)
	entries, err := os.ReadDir(studyDir)
	if err != nil {
		if os.IsNotExist(err) {
			walLogger.Debugf("no wal dir for study %s", studyID)
			return nil, nil
		}
		walLogger.Errorf("read wal dir for study %s failed: %v", studyID, err)
		return nil, fmt.Errorf("read wal dir: %w", err)
	}

	var records []WALRecord
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".wal" {
			continue
		}
		path := filepath.Join(studyDir, entry.Name())
		recs, err := w.readWalFile(path)
		if err != nil {
			walLogger.Warnf("read wal file %s failed: %v", path, err)
			return nil, fmt.Errorf("read wal file %s: %w", path, err)
		}
		records = append(records, recs...)
	}

	walLogger.Infof("recovered %d WAL records for study %s", len(records), studyID)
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
			walLogger.Warnf("close wal file for study %s failed: %v", studyID, err)
			lastErr = err
		}
	}
	walLogger.Infof("WAL closed (%d files)", len(w.files))
	return lastErr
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
		seq:     uint64(seq),
		recSeq:  0,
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
	seq     uint64
	recSeq  uint64
	studyID string
	mu      sync.Mutex
}

func (wf *walFile) nextSeq() uint64 {
	wf.recSeq++
	return wf.seq<<32 | wf.recSeq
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

	// Simple checksum (sum of bytes)
	var crc uint32
	for _, b := range buf[:28+len(studyIDBytes)] {
		crc += uint32(b)
	}
	binary.LittleEndian.PutUint32(buf[28+len(studyIDBytes):], crc)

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

	if uint32(len(data)) < 28+studyLen+4 {
		return WALRecord{}, fmt.Errorf("incomplete study ID")
	}

	studyID := string(data[28 : 28+studyLen])

	return WALRecord{
		Sequence:    seq,
		StudyID:     studyID,
		ChannelID:   chID,
		SampleIndex: idx,
		Value:       val,
	}, nil
}

// Checkpoint marks a point after which WAL records can be discarded
func (w *WAL) Checkpoint(studyID string, upTo time.Time) error {
	// P0: simple implementation - delete old WAL files
	// TODO: implement proper checkpointing with sequence numbers
	walLogger.Infof("checkpointing WAL for study %s up to %v", studyID, upTo)
	studyDir := filepath.Join(w.basePath, studyID)
	entries, err := os.ReadDir(studyDir)
	if err != nil {
		walLogger.Warnf("read study dir for checkpoint %s failed: %v", studyID, err)
		return err
	}

	deleted := 0
	for _, entry := range entries {
		if !entry.IsDir() && filepath.Ext(entry.Name()) == ".wal" {
			path := filepath.Join(studyDir, entry.Name())
			info, err := entry.Info()
			if err != nil {
				continue
			}
			if info.ModTime().Before(upTo) {
				if err := os.Remove(path); err != nil {
					walLogger.Warnf("remove old wal %s failed: %v", path, err)
				} else {
					deleted++
				}
			}
		}
	}
	walLogger.Infof("checkpoint complete for study %s: removed %d old WAL files", studyID, deleted)
	return nil
}
