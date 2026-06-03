package ingest

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/go-edflib"
	"github.com/eegdb/eegdb/pkg/sstable"
)

var ingestLogger = common.L("ingest")

// EDFImporter imports EDF/BDF files into EEGDB via Teuniz EDFlib.
type EDFImporter struct {
	outputDir       string
	blockDurationMs uint32
}

// NewEDFImporter creates a new EDF importer. blockDurationMs 0 uses common.DefaultBlockDurationMs.
func NewEDFImporter(outputDir string, blockDurationMs uint32) *EDFImporter {
	if blockDurationMs == 0 {
		blockDurationMs = common.DefaultBlockDurationMs
	}
	return &EDFImporter{outputDir: outputDir, blockDurationMs: blockDurationMs}
}

// ImportResult contains the result of an import operation.
type ImportResult struct {
	StudyID     string
	NumChannels int
	NumSamples  int64
	NumBlocks   int
	Duration    time.Duration
	SSTablePath string
	Channels    []common.ChannelDef
	Events      []common.Event
	StartIndex  uint64
	EndIndex    uint64
	StartTime            time.Time
	DataRecordDurSec     float64
	SourceFileFormat     string
	SourceFormatWarning  string
	PatientID            string
}

// Import reads an EDF/BDF file and produces an SSTable + Study metadata.
func (imp *EDFImporter) Import(filePath string, studyID string, attrs common.StudyAttrs) (*ImportResult, error) {
	defer common.StartTimer(ingestLogger, "import", "file_path", filePath, "study_id", studyID)()
	ingestLogger.Info("starting EDF import (edflib)", "file_path", filePath, "study_id", studyID)

	reader, err := edflib.OpenRead(filePath, true)
	if err != nil {
		ingestLogger.Error("open edf file failed", "file_path", filePath, "err", err)
		return nil, fmt.Errorf("open edf: %w", err)
	}
	defer reader.Close()

	hdr := reader.Header()
	sourceFormat := FileTypeName(hdr.FileType)
	formatWarning := ExtensionMismatchMessage(filePath, hdr.FileType)
	ingestLogger.Info("EDF header parsed",
		"file_type", hdr.FileType,
		"source_file_format", sourceFormat,
		"signals", hdr.NumSignals,
		"records", hdr.DataRecords,
		"duration_sec", hdr.DataRecordDurSec,
		"annotations", len(hdr.Annotations))
	if formatWarning != "" {
		ingestLogger.Warn("filename extension does not match file content",
			"file_path", filePath,
			"detected_format", sourceFormat,
			"warning", formatWarning)
	}

	if err := validateEDFFileHeader(hdr); err != nil {
		ingestLogger.Error("edf header validation failed", "file_path", filePath, "err", err)
		return nil, fmt.Errorf("invalid edf parameters: %w", err)
	}

	if err := os.MkdirAll(imp.outputDir, 0755); err != nil {
		return nil, fmt.Errorf("create output dir: %w", err)
	}

	outputPath := filepath.Join(imp.outputDir, studyID+common.SSTableFileExt)
	writer, err := sstable.NewWriter(outputPath, imp.blockDurationMs)
	if err != nil {
		return nil, fmt.Errorf("create sstable writer: %w", err)
	}

	channels := edfHeaderToChannels(hdr)
	if err := writer.WriteChannelDirectory(channels); err != nil {
		writer.Close()
		return nil, fmt.Errorf("write channel directory: %w", err)
	}

	durRec := hdr.DataRecordDurSec
	if durRec <= 0 {
		durRec = 1.0
	}
	blockDurationSec := float64(imp.blockDurationMs) / 1000.0
	recordsPerBlock := int(math.Ceil(blockDurationSec / durRec))
	if recordsPerBlock < 1 {
		recordsPerBlock = 1
	}

	numRecords := int(hdr.DataRecords)
	if numRecords <= 0 {
		writer.Close()
		return nil, fmt.Errorf("edf file has no data records")
	}

	bdf := edflib.IsBDF(hdr.FileType)
	blockBuffers16 := make([][]int16, hdr.NumSignals)
	blockBuffers24 := make([][]int32, hdr.NumSignals)
	var blockRecordStart int

	for rec := 0; rec < numRecords; rec++ {
		for sig := 0; sig < hdr.NumSignals; sig++ {
			if bdf {
				samples24, err := readRecordSamplesInt24(reader, hdr, sig)
				if err != nil {
					writer.Close()
					return nil, fmt.Errorf("read record %d signal %d: %w", rec, sig, err)
				}
				blockBuffers24[sig] = append(blockBuffers24[sig], samples24...)
				continue
			}
			samples16, err := readRecordSamples(reader, hdr, sig)
			if err != nil {
				writer.Close()
				return nil, fmt.Errorf("read record %d signal %d: %w", rec, sig, err)
			}
			blockBuffers16[sig] = append(blockBuffers16[sig], samples16...)
		}

		blockRecordCount := (rec - blockRecordStart) + 1
		isLastRecord := rec == numRecords-1
		if blockRecordCount < recordsPerBlock && !isLastRecord {
			continue
		}

		var chunks []common.ColumnChunk
		for sig := 0; sig < hdr.NumSignals; sig++ {
			startIndex := uint64(blockRecordStart * hdr.Signals[sig].SamplesPerRecord)
			if bdf {
				if len(blockBuffers24[sig]) == 0 {
					continue
				}
				chunks = append(chunks, common.ColumnChunk{
					ChannelID:  uint16(sig),
					DataType:   common.DataTypeADC_RAW_INT24,
					Samples24:  append([]int32(nil), blockBuffers24[sig]...),
					StartIndex: startIndex,
				})
				continue
			}
			if len(blockBuffers16[sig]) == 0 {
				continue
			}
			chunks = append(chunks, common.ColumnChunk{
				ChannelID:  uint16(sig),
				DataType:   common.DataTypeADC_RAW_INT16,
				Samples:    append([]int16(nil), blockBuffers16[sig]...),
				StartIndex: startIndex,
			})
		}
		if len(chunks) > 0 {
			blockStartIndex := int64(blockRecordStart * hdr.Signals[0].SamplesPerRecord)
			if err := writer.WriteBlock(blockStartIndex, chunks); err != nil {
				writer.Close()
				return nil, fmt.Errorf("write block: %w", err)
			}
		}
		for sig := 0; sig < hdr.NumSignals; sig++ {
			blockBuffers16[sig] = blockBuffers16[sig][:0]
			blockBuffers24[sig] = blockBuffers24[sig][:0]
		}
		blockRecordStart = rec + 1
	}

	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("close writer: %w", err)
	}

	endIndex := uint64(0)
	if hdr.NumSignals > 0 {
		endIndex = uint64(numRecords * hdr.Signals[0].SamplesPerRecord)
	}
	events := edfAnnotationsToEvents(hdr.Annotations, hdr.StartTime)

	patientID := hdr.PatientCode
	if patientID == "" {
		patientID = hdr.Patient
	}

	return &ImportResult{
		StudyID:     studyID,
		PatientID:   patientID,
		NumChannels: hdr.NumSignals,
		NumSamples:  int64(endIndex),
		NumBlocks:   writer.BlockCount(),
		Duration:    time.Duration(float64(numRecords)*durRec) * time.Second,
		SSTablePath: outputPath,
		Channels:    channels,
		Events:      events,
		StartIndex:  0,
		EndIndex:    endIndex,
		StartTime:           hdr.StartTime,
		DataRecordDurSec:    durRec,
		SourceFileFormat:    sourceFormat,
		SourceFormatWarning: formatWarning,
	}, nil
}

// readRecordSamples reads one data record for a signal. BDF 24-bit samples are normalized to SSTable int16 storage.
func readRecordSamples(reader *edflib.Reader, hdr edflib.Header, sig int) ([]int16, error) {
	return reader.ReadRecordDigital(sig)
}

// readRecordSamplesInt24 reads one BDF data record as full-width digital int32 values.
func readRecordSamplesInt24(reader *edflib.Reader, hdr edflib.Header, sig int) ([]int32, error) {
	sh := hdr.Signals[sig]
	return reader.ReadDigital(sig, sh.SamplesPerRecord)
}

func edfHeaderToChannels(hdr edflib.Header) []common.ChannelDef {
	channels := make([]common.ChannelDef, hdr.NumSignals)
	for i, sig := range hdr.Signals {
		ch := common.ChannelDef{
			Label:            strings.TrimSpace(sig.Label),
			Type:             "EEG",
			Unit:             strings.TrimSpace(sig.PhysicalDim),
			ChannelID:        uint16(i),
			DataType:         common.DataTypeADC_RAW_INT16,
			SampleRate:       sig.SampleRate,
			SamplesPerRecord: sig.SamplesPerRecord,
			PhysicalMin: sig.PhysicalMin,
			PhysicalMax: sig.PhysicalMax,
			DigitalMin:  int32(sig.DigitalMin),
			DigitalMax:  int32(sig.DigitalMax),
			Transducer:  strings.TrimSpace(sig.Transducer),
			Prefilter:   strings.TrimSpace(sig.Prefilter),
		}
		digSpan := sig.DigitalMax - sig.DigitalMin
		ch.ScaleFactor = (sig.PhysicalMax - sig.PhysicalMin) / float64(digSpan)
		ch.Offset = sig.PhysicalMin - ch.ScaleFactor*float64(sig.DigitalMin)
		if edflib.IsBDF(hdr.FileType) {
			ch.DataType = common.DataTypeADC_RAW_INT24
		}
		channels[i] = ch
	}
	return channels
}

func edfAnnotationsToEvents(annots []edflib.Annotation, start time.Time) []common.Event {
	if len(annots) == 0 {
		return nil
	}
	startUs := start.UnixMicro()
	events := make([]common.Event, 0, len(annots))
	for _, a := range annots {
		text := a.Text
		if text == "" {
			continue
		}
		events = append(events, common.Event{
			Onset:       startUs + a.OnsetUs,
			Duration:    a.DurationUs,
			ChannelID:   0xFFFF,
			Code:        text,
			Description: text,
		})
	}
	return events
}
