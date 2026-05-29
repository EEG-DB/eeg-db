package ingest

import (
	"bufio"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/sstable"
)

var ingestLogger = common.L("ingest")

// EDFImporter imports EDF files into EEGDB
type EDFImporter struct {
	outputDir string
}

// NewEDFImporter creates a new EDF importer
func NewEDFImporter(outputDir string) *EDFImporter {
	return &EDFImporter{outputDir: outputDir}
}

// ImportResult contains the result of an import operation
type ImportResult struct {
	StudyID     string
	NumChannels int
	NumSamples  int64
	NumBlocks   int
	Duration    time.Duration
	SSTablePath string
	Channels    []common.ChannelDef
	StartIndex  uint64
	EndIndex    uint64
}

// Import reads an EDF file and produces an SSTable + Study metadata.
// Data is streamed record-by-record to avoid loading entire files into memory.
func (imp *EDFImporter) Import(filePath string, studyID string, attrs common.StudyAttrs) (*ImportResult, error) {
	defer common.StartTimer(ingestLogger, "import", "file_path", filePath, "study_id", studyID)()
	ingestLogger.Info("starting EDF import", "file_path", filePath, "study_id", studyID)
	file, err := os.Open(filePath)
	if err != nil {
		ingestLogger.Error("open edf file failed", "file_path", filePath, "err", err)
		return nil, fmt.Errorf("open edf file: %w", err)
	}
	defer file.Close()

	header, err := parseEDFHeader(file)
	if err != nil {
		ingestLogger.Error("parse edf header failed", "file_path", filePath, "err", err)
		return nil, fmt.Errorf("parse edf header: %w", err)
	}
	ingestLogger.Info("EDF header parsed", "version", header.Version, "signals", header.NumSignals, "records", header.NumDataRecords, "duration_sec", header.DurationOfRecord)

	if err := os.MkdirAll(imp.outputDir, 0755); err != nil {
		ingestLogger.Error("create output dir failed", "output_dir", imp.outputDir, "err", err)
		return nil, fmt.Errorf("create output dir: %w", err)
	}

	outputPath := filepath.Join(imp.outputDir, studyID+".eegs")
	writer, err := sstable.NewWriter(outputPath, common.DefaultBlockDurationMs)
	if err != nil {
		ingestLogger.Error("create sstable writer failed", "output_path", outputPath, "err", err)
		return nil, fmt.Errorf("create sstable writer: %w", err)
	}

	channels := make([]common.ChannelDef, header.NumSignals)
	for i := 0; i < header.NumSignals; i++ {
		sig := header.Signals[i]
		channels[i] = common.ChannelDef{
			Label:       strings.TrimSpace(sig.Label),
			Type:        "EEG",
			Unit:        strings.TrimSpace(sig.PhysicalDimension),
			ChannelID:   uint16(i),
			DataType:    common.DataTypeADC_RAW_INT16,
			SampleRate:  float64(sig.SamplesPerRecord) / header.DurationOfRecord,
			PhysicalMin: sig.PhysicalMin,
			PhysicalMax: sig.PhysicalMax,
			DigitalMin:  int32(sig.DigitalMin),
			DigitalMax:  int32(sig.DigitalMax),
			Transducer:  strings.TrimSpace(sig.Transducer),
			Prefilter:   strings.TrimSpace(sig.Prefilter),
		}
		if sig.DigitalMax != sig.DigitalMin {
			channels[i].ScaleFactor = (sig.PhysicalMax - sig.PhysicalMin) / float64(sig.DigitalMax-sig.DigitalMin)
			channels[i].Offset = sig.PhysicalMin - channels[i].ScaleFactor*float64(sig.DigitalMin)
		}
	}

	if err := writer.WriteChannelDirectory(channels); err != nil {
		return nil, fmt.Errorf("write channel directory: %w", err)
	}

	numRecords := header.NumDataRecords
	if numRecords < 0 {
		fi, _ := file.Stat()
		dataSize := fi.Size() - int64(header.HeaderSize)
		recordSize := int64(0)
		for _, sig := range header.Signals {
			recordSize += int64(sig.SamplesPerRecord * 2)
		}
		if recordSize <= 0 {
			return nil, fmt.Errorf("invalid EDF record size")
		}
		numRecords = int(dataSize / recordSize)
		ingestLogger.Warn("estimated numRecords from file size", "num_records", numRecords)
	}

	durRec := header.DurationOfRecord
	if durRec <= 0 {
		durRec = 1.0
	}

	blockDurationSec := float64(common.DefaultBlockDurationMs) / 1000.0
	recordsPerBlock := int(math.Ceil(blockDurationSec / durRec))
	if recordsPerBlock < 1 {
		recordsPerBlock = 1
	}

	reader := bufio.NewReader(file)
	blockBuffers := make([][]int16, header.NumSignals)

	for rec := 0; rec < numRecords; rec++ {
		for ch := 0; ch < header.NumSignals; ch++ {
			nSamples := header.Signals[ch].SamplesPerRecord
			for s := 0; s < nSamples; s++ {
				buf := make([]byte, 2)
				if _, err := reader.Read(buf); err != nil {
					ingestLogger.Error("read sample failed", "record", rec, "channel", ch, "sample", s, "err", err)
					writer.Close()
					return nil, fmt.Errorf("read sample at record %d channel %d sample %d: %w", rec, ch, s, err)
				}
				val := int16(buf[0]) | int16(buf[1])<<8
				blockBuffers[ch] = append(blockBuffers[ch], val)
			}
		}

		blockRecordCount := (rec % recordsPerBlock) + 1
		isLastRecord := rec == numRecords-1
		if blockRecordCount < recordsPerBlock && !isLastRecord {
			continue
		}

		blockRecordStart := rec - blockRecordCount + 1
		var chunks []common.ColumnChunk
		for ch := 0; ch < header.NumSignals; ch++ {
			if len(blockBuffers[ch]) == 0 {
				continue
			}
			startIndex := uint64(blockRecordStart * header.Signals[ch].SamplesPerRecord)
			samples := blockBuffers[ch]
			chunks = append(chunks, common.ColumnChunk{
				ChannelID:  uint16(ch),
				DataType:   common.DataTypeADC_RAW_INT16,
				Samples:    samples,
				StartIndex: startIndex,
			})
		}

		if len(chunks) > 0 {
			blockStartIndex := int64(blockRecordStart * header.Signals[0].SamplesPerRecord)
			if err := writer.WriteBlock(blockStartIndex, chunks); err != nil {
				writer.Close()
				return nil, fmt.Errorf("write block: %w", err)
			}
		}

		for ch := range blockBuffers {
			blockBuffers[ch] = blockBuffers[ch][:0]
		}
	}

	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("close writer: %w", err)
	}

	duration := time.Duration(float64(numRecords)*durRec) * time.Second
	endIndex := uint64(0)
	if header.NumSignals > 0 && numRecords > 0 {
		endIndex = uint64(numRecords * header.Signals[0].SamplesPerRecord)
	}

	return &ImportResult{
		StudyID:     studyID,
		NumChannels: header.NumSignals,
		NumSamples:  int64(endIndex),
		NumBlocks:   writer.BlockCount(),
		Duration:    duration,
		SSTablePath: outputPath,
		Channels:    channels,
		StartIndex:  0,
		EndIndex:    endIndex,
	}, nil
}

// EDFHeader represents the parsed EDF header
type EDFHeader struct {
	Version          string
	PatientID        string
	RecordingID      string
	StartTime        time.Time
	HeaderSize       int
	NumDataRecords   int
	DurationOfRecord float64
	NumSignals       int
	Signals          []EDFSignal
}

// EDFSignal represents signal header info
type EDFSignal struct {
	Label             string
	Transducer        string
	PhysicalDimension string
	PhysicalMin       float64
	PhysicalMax       float64
	DigitalMin        int
	DigitalMax        int
	Prefilter         string
	SamplesPerRecord  int
}

func parseEDFHeader(file *os.File) (*EDFHeader, error) {
	buf := make([]byte, 256)
	if _, err := file.Read(buf); err != nil {
		return nil, fmt.Errorf("read main header: %w", err)
	}

	h := &EDFHeader{}
	h.Version = strings.TrimSpace(string(buf[0:8]))
	h.PatientID = strings.TrimSpace(string(buf[8:88]))
	h.RecordingID = strings.TrimSpace(string(buf[88:168]))

	startDate := strings.TrimSpace(string(buf[168:176]))
	startTime := strings.TrimSpace(string(buf[176:184]))
	startDateTime, err := time.Parse("02.01.06 15.04.05", startDate+" "+startTime)
	if err != nil {
		startDateTime = time.Now()
	}
	h.StartTime = startDateTime

	headerSize, _ := strconv.Atoi(strings.TrimSpace(string(buf[184:192])))
	h.HeaderSize = headerSize

	numDataRecords, _ := strconv.Atoi(strings.TrimSpace(string(buf[236:244])))
	h.NumDataRecords = numDataRecords

	durationOfRecord, _ := strconv.ParseFloat(strings.TrimSpace(string(buf[244:252])), 64)
	h.DurationOfRecord = durationOfRecord

	numSignals, _ := strconv.Atoi(strings.TrimSpace(string(buf[252:256])))
	h.NumSignals = numSignals

	fieldSizes := []int{16, 80, 8, 8, 8, 8, 8, 80, 8, 32}
	totalSignalHeaderSize := 0
	for _, fs := range fieldSizes {
		totalSignalHeaderSize += numSignals * fs
	}
	signalBuf := make([]byte, totalSignalHeaderSize)
	if _, err := file.Read(signalBuf); err != nil {
		return nil, fmt.Errorf("read signal headers: %w", err)
	}

	h.Signals = make([]EDFSignal, numSignals)
	offset := 0
	for i := 0; i < numSignals; i++ {
		h.Signals[i].Label = strings.TrimSpace(string(signalBuf[offset : offset+16]))
		offset += 16
	}
	for i := 0; i < numSignals; i++ {
		h.Signals[i].Transducer = strings.TrimSpace(string(signalBuf[offset : offset+80]))
		offset += 80
	}
	for i := 0; i < numSignals; i++ {
		h.Signals[i].PhysicalDimension = strings.TrimSpace(string(signalBuf[offset : offset+8]))
		offset += 8
	}
	for i := 0; i < numSignals; i++ {
		h.Signals[i].PhysicalMin = parseFloat(string(signalBuf[offset : offset+8]))
		offset += 8
	}
	for i := 0; i < numSignals; i++ {
		h.Signals[i].PhysicalMax = parseFloat(string(signalBuf[offset : offset+8]))
		offset += 8
	}
	for i := 0; i < numSignals; i++ {
		h.Signals[i].DigitalMin = parseInt(string(signalBuf[offset : offset+8]))
		offset += 8
	}
	for i := 0; i < numSignals; i++ {
		h.Signals[i].DigitalMax = parseInt(string(signalBuf[offset : offset+8]))
		offset += 8
	}
	for i := 0; i < numSignals; i++ {
		h.Signals[i].Prefilter = strings.TrimSpace(string(signalBuf[offset : offset+80]))
		offset += 80
	}
	for i := 0; i < numSignals; i++ {
		h.Signals[i].SamplesPerRecord = parseInt(string(signalBuf[offset : offset+8]))
		offset += 8
	}

	return h, nil
}

func parseFloat(s string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v
}

func parseInt(s string) int {
	v, _ := strconv.Atoi(strings.TrimSpace(s))
	return v
}
