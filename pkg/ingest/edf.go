package ingest

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/sstable"
)

var ingestLogger = common.NewDefaultLogger("ingest")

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
	StudyID       string
	NumChannels   int
	NumSamples    int64
	NumBlocks     int
	Duration      time.Duration
	SSTablePath   string
	Channels      []common.ChannelDef
}

// Import reads an EDF file and produces an SSTable + Study metadata
func (imp *EDFImporter) Import(filePath string, studyID string, attrs common.StudyAttrs) (*ImportResult, error) {
	ingestLogger.Infof("starting EDF import: %s -> study %s", filePath, studyID)
	file, err := os.Open(filePath)
	if err != nil {
		ingestLogger.Errorf("open edf file %s failed: %v", filePath, err)
		return nil, fmt.Errorf("open edf file: %w", err)
	}
	defer file.Close()

	// Parse EDF header
	header, err := parseEDFHeader(file)
	if err != nil {
		ingestLogger.Errorf("parse edf header %s failed: %v", filePath, err)
		return nil, fmt.Errorf("parse edf header: %w", err)
	}
	ingestLogger.Infof("EDF header parsed: version=%s signals=%d records=%d duration=%.3fs",
		header.Version, header.NumSignals, header.NumDataRecords, header.DurationOfRecord)

	// Create output SSTable
	if err := os.MkdirAll(imp.outputDir, 0755); err != nil {
		ingestLogger.Errorf("create output dir %s failed: %v", imp.outputDir, err)
		return nil, fmt.Errorf("create output dir: %w", err)
	}

	outputPath := filepath.Join(imp.outputDir, studyID+".eegs")
	writer, err := sstable.NewWriter(outputPath, common.DefaultBlockDurationMs)
	if err != nil {
		ingestLogger.Errorf("create sstable writer %s failed: %v", outputPath, err)
		return nil, fmt.Errorf("create sstable writer: %w", err)
	}

	// Convert EDF channels to our ChannelDef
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

		// Calculate scale factor
		if sig.DigitalMax != sig.DigitalMin {
			channels[i].ScaleFactor = (sig.PhysicalMax - sig.PhysicalMin) / float64(sig.DigitalMax-sig.DigitalMin)
			channels[i].Offset = sig.PhysicalMin - channels[i].ScaleFactor*float64(sig.DigitalMin)
		}
	}

	if err := writer.WriteChannelDirectory(channels); err != nil {
		ingestLogger.Errorf("write channel directory failed: %v", err)
		return nil, fmt.Errorf("write channel directory: %w", err)
	}

	// Read data records and convert to blocks
	numRecords := header.NumDataRecords
	if numRecords < 0 {
		// Unknown number of records, estimate from file size
		fi, _ := file.Stat()
		dataSize := fi.Size() - int64(header.HeaderSize)
		recordSize := int64(0)
		for _, sig := range header.Signals {
			recordSize += int64(sig.SamplesPerRecord * 2) // 2 bytes per sample
		}
		numRecords = int(dataSize / recordSize)
		ingestLogger.Warnf("estimated numRecords=%d from file size", numRecords)
	}

	// Read and process data records
	samplesPerRecord := make([][]int16, header.NumSignals)
	for i := range samplesPerRecord {
		samplesPerRecord[i] = make([]int16, 0, header.Signals[i].SamplesPerRecord*numRecords)
	}

	reader := bufio.NewReader(file)
	for rec := 0; rec < numRecords; rec++ {
		for ch := 0; ch < header.NumSignals; ch++ {
			nSamples := header.Signals[ch].SamplesPerRecord
			for s := 0; s < nSamples; s++ {
				// Read 2-byte little-endian integer
				buf := make([]byte, 2)
				if _, err := reader.Read(buf); err != nil {
					ingestLogger.Errorf("read sample failed at record %d channel %d sample %d: %v", rec, ch, s, err)
					return nil, fmt.Errorf("read sample at record %d channel %d sample %d: %w", rec, ch, s, err)
				}
				val := int16(buf[0]) | int16(buf[1])<<8
				samplesPerRecord[ch] = append(samplesPerRecord[ch], val)
			}
		}
	}

	// Group into blocks (1 second each by default)
	blockDurationSec := float64(common.DefaultBlockDurationMs) / 1000.0

	for blockStart := 0; blockStart < numRecords; blockStart += int(blockDurationSec) {
		blockEnd := blockStart + int(blockDurationSec)
		if blockEnd > numRecords {
			blockEnd = numRecords
		}

		var chunks []common.ColumnChunk
		for ch := 0; ch < header.NumSignals; ch++ {
			spr := header.Signals[ch].SamplesPerRecord
			startSample := blockStart * spr
			endSample := blockEnd * spr
			if endSample > len(samplesPerRecord[ch]) {
				endSample = len(samplesPerRecord[ch])
			}

			if startSample >= endSample {
				continue
			}

			chunks = append(chunks, common.ColumnChunk{
				ChannelID: uint16(ch),
				DataType:  common.DataTypeADC_RAW_INT16,
				Samples:   samplesPerRecord[ch][startSample:endSample],
			})
		}

		if len(chunks) > 0 {
			// Calculate starting sample index for this block
			blockStartIndex := int64(blockStart * int(blockDurationSec) * int(header.Signals[0].SamplesPerRecord))
			if err := writer.WriteBlock(blockStartIndex, chunks); err != nil {
				return nil, fmt.Errorf("write block: %w", err)
			}
		}
	}

	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("close writer: %w", err)
	}

	// Calculate duration
	duration := time.Duration(float64(numRecords)*header.DurationOfRecord) * time.Second

	return &ImportResult{
		StudyID:     studyID,
		NumChannels: header.NumSignals,
		NumSamples:  int64(len(samplesPerRecord[0])),
		NumBlocks:   writer.BlockCount(),
		Duration:    duration,
		SSTablePath: outputPath,
		Channels:    channels,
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

	// Parse start date and time
	startDate := strings.TrimSpace(string(buf[168:176]))
	startTime := strings.TrimSpace(string(buf[176:184]))
	startDateTime, err := time.Parse("02.01.06 15.04.05", startDate+" "+startTime)
	if err != nil {
		startDateTime = time.Now() // Fallback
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

	// Read signal headers
	// EDF signal headers are stored field-by-field (all labels first, then all transducers, etc.)
	// Field sizes per signal: label(16), transducer(80), physdim(8), physmin(8), physmax(8),
	//                         digmin(8), digmax(8), prefilter(80), samples_per_record(8), reserved(32)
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
	// Labels: ns x 16 bytes
	for i := 0; i < numSignals; i++ {
		h.Signals[i].Label = strings.TrimSpace(string(signalBuf[offset : offset+16]))
		offset += 16
	}
	// Transducers: ns x 80 bytes
	for i := 0; i < numSignals; i++ {
		h.Signals[i].Transducer = strings.TrimSpace(string(signalBuf[offset : offset+80]))
		offset += 80
	}
	// Physical dimension: ns x 8 bytes
	for i := 0; i < numSignals; i++ {
		h.Signals[i].PhysicalDimension = strings.TrimSpace(string(signalBuf[offset : offset+8]))
		offset += 8
	}
	// Physical min: ns x 8 bytes
	for i := 0; i < numSignals; i++ {
		h.Signals[i].PhysicalMin = parseFloat(string(signalBuf[offset : offset+8]))
		offset += 8
	}
	// Physical max: ns x 8 bytes
	for i := 0; i < numSignals; i++ {
		h.Signals[i].PhysicalMax = parseFloat(string(signalBuf[offset : offset+8]))
		offset += 8
	}
	// Digital min: ns x 8 bytes
	for i := 0; i < numSignals; i++ {
		h.Signals[i].DigitalMin = parseInt(string(signalBuf[offset : offset+8]))
		offset += 8
	}
	// Digital max: ns x 8 bytes
	for i := 0; i < numSignals; i++ {
		h.Signals[i].DigitalMax = parseInt(string(signalBuf[offset : offset+8]))
		offset += 8
	}
	// Prefiltering: ns x 80 bytes
	for i := 0; i < numSignals; i++ {
		h.Signals[i].Prefilter = strings.TrimSpace(string(signalBuf[offset : offset+80]))
		offset += 80
	}
	// Samples per record: ns x 8 bytes
	for i := 0; i < numSignals; i++ {
		h.Signals[i].SamplesPerRecord = parseInt(string(signalBuf[offset : offset+8]))
		offset += 8
	}
	// Reserved: ns x 32 bytes (skip)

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
