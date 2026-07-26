package ingest

import (
	"context"
	"strings"
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/logging"
	"github.com/eegdb/go-edflib"
)

var ingestLogger = logging.L("ingest")

// EDFImporter imports EDF/BDF files into EEGDB via Teuniz EDFlib.
type EDFImporter struct {
	outputDir          string
	maxBlockDurationMs uint32 // cap for a single block; continuous EDF fills one block up to this
	blockCodec         eegcodec.BlockCodec
	lossyCodec         eegcodec.LossyCodec
	lossyParams        eegcodec.LossyParams
	// FailAfterRecord aborts import after N records (test hook; 0 = disabled).
	FailAfterRecord int
}

// NewEDFImporter creates a new EDF importer.
// maxBlockDurationMs is the maximum span of one block; continuous data uses a single block until this cap.
func NewEDFImporter(outputDir string, maxBlockDurationMs uint32, blockCodec eegcodec.BlockCodec, lossyCodec eegcodec.LossyCodec, lossyParams eegcodec.LossyParams) *EDFImporter {
	if maxBlockDurationMs == 0 {
		maxBlockDurationMs = domain.DefaultImportBlockDurationMs
	}
	if !eegcodec.ValidBlockCodec(blockCodec) {
		blockCodec = eegcodec.BlockCodecBest
	}
	if lossyParams == (eegcodec.LossyParams{}) {
		lossyParams = eegcodec.DefaultLossyParams()
	}
	return &EDFImporter{
		outputDir:          outputDir,
		maxBlockDurationMs: maxBlockDurationMs,
		blockCodec:         blockCodec,
		lossyCodec:         lossyCodec,
		lossyParams:        lossyParams,
	}
}

// ImportResult contains the result of an import operation.
type ImportResult struct {
	StudyID             string
	NumChannels         int
	NumSamples          int64
	NumBlocks           int
	Duration            time.Duration
	SSTablePath         string
	Channels            []domain.ChannelDef
	Events              []domain.Event
	StartIndex          uint64
	EndIndex            uint64
	StartTime           time.Time
	DataRecordDurSec    float64
	SourceFileFormat    string
	SourceFormatWarning string
	PatientID           string
	Completed           bool
	LastRecord          int
}

// Import reads an EDF/BDF file and produces an SSTable + Study metadata.
func (imp *EDFImporter) Import(filePath string, studyID string, attrs domain.StudyAttrs) (*ImportResult, error) {
	return imp.ImportContext(context.Background(), filePath, studyID, attrs)
}

func (imp *EDFImporter) ImportContext(ctx context.Context, filePath string, studyID string, attrs domain.StudyAttrs) (*ImportResult, error) {
	return imp.importRecords(ctx, filePath, studyID, attrs, 0, 0)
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

func edfHeaderToChannels(hdr edflib.Header) []domain.ChannelDef {
	channels := make([]domain.ChannelDef, hdr.NumSignals)
	for i, sig := range hdr.Signals {
		ch := domain.ChannelDef{
			Label:            strings.TrimSpace(sig.Label),
			Type:             "EEG",
			Unit:             strings.TrimSpace(sig.PhysicalDim),
			ChannelID:        uint16(i),
			DataType:         domain.DataTypeADC_RAW_INT16,
			SampleRate:       sig.SampleRate,
			SamplesPerRecord: sig.SamplesPerRecord,
			PhysicalMin:      sig.PhysicalMin,
			PhysicalMax:      sig.PhysicalMax,
			DigitalMin:       int32(sig.DigitalMin),
			DigitalMax:       int32(sig.DigitalMax),
			Transducer:       strings.TrimSpace(sig.Transducer),
			Prefilter:        strings.TrimSpace(sig.Prefilter),
		}
		digSpan := sig.DigitalMax - sig.DigitalMin
		ch.ScaleFactor = (sig.PhysicalMax - sig.PhysicalMin) / float64(digSpan)
		ch.Offset = sig.PhysicalMin - ch.ScaleFactor*float64(sig.DigitalMin)
		if edflib.IsBDF(hdr.FileType) {
			ch.DataType = domain.DataTypeADC_RAW_INT24
		}
		channels[i] = ch
	}
	return channels
}

func edfAnnotationsToEvents(annots []edflib.Annotation, start time.Time) []domain.Event {
	if len(annots) == 0 {
		return nil
	}
	startUs := start.UnixMicro()
	events := make([]domain.Event, 0, len(annots))
	for _, a := range annots {
		text := a.Text
		if text == "" {
			continue
		}
		events = append(events, domain.Event{
			Type:        domain.EventTypeMarker,
			Onset:       startUs + a.OnsetUs,
			Duration:    a.DurationUs,
			ChannelID:   0xFFFF,
			Code:        text,
			Description: text,
		})
	}
	return events
}
