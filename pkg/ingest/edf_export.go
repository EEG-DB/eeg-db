package ingest

import (
	"fmt"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/go-edflib"
	"github.com/eegdb/eegdb/pkg/sstable"
)

// EDFExporter exports EEGDB Study data to EDF+ via Teuniz EDFlib.
type EDFExporter struct{}

// NewEDFExporter creates a new EDF exporter.
func NewEDFExporter() *EDFExporter {
	return &EDFExporter{}
}

// ExportResult contains the result of an export operation.
type ExportResult struct {
	OutputPath  string
	NumChannels int
	NumRecords  int
	NumSamples  int64
}

// Export writes a Study's data to an EDF+ file (16-bit signals + annotations).
func (exp *EDFExporter) Export(study *common.Study, outputPath string) (*ExportResult, error) {
	if len(study.Channels) == 0 {
		return nil, fmt.Errorf("study has no channels")
	}
	if len(study.SSTableFiles) == 0 {
		return nil, fmt.Errorf("study has no SSTable files")
	}

	channelSamples, totalSamples, err := loadStudySamples(study)
	if err != nil {
		return nil, err
	}
	if totalSamples == 0 {
		return nil, fmt.Errorf("no samples found for export")
	}

	durationOfRecord := 1.0
	signals := make([]edflib.SignalHeader, len(study.Channels))
	for i, ch := range study.Channels {
		spr := int(ch.SampleRate * durationOfRecord)
		if spr < 1 {
			spr = 1
		}
		digMin, digMax := edflib.EDF16DigitalRange(int(ch.DigitalMin), int(ch.DigitalMax))
		signals[i] = edflib.SignalHeader{
			Label:            ch.Label,
			Transducer:       ch.Transducer,
			PhysicalDim:      ch.Unit,
			PhysicalMin:      ch.PhysicalMin,
			PhysicalMax:      ch.PhysicalMax,
			DigitalMin:       digMin,
			DigitalMax:       digMax,
			SamplesPerRecord: spr,
			SampleRate:       ch.SampleRate,
			Prefilter:        ch.Prefilter,
		}
	}

	numRecords := totalSamples / signals[0].SamplesPerRecord
	if totalSamples%signals[0].SamplesPerRecord != 0 {
		numRecords++
	}

	w, err := edflib.CreateWriter(outputPath, edflib.FileTypeEDFPlus, len(study.Channels))
	if err != nil {
		return nil, fmt.Errorf("create edf writer: %w", err)
	}
	defer w.Close()

	startTime := time.Now().UTC()
	_ = w.SetStartTime(startTime)
	if study.PatientID != "" {
		_ = w.SetPatientCode(study.PatientID)
	}
	_ = w.SetRecordingAdditional(study.StudyID)

	for i, sig := range signals {
		if err := w.ConfigureSignal(i, sig); err != nil {
			return nil, fmt.Errorf("configure signal %d: %w", i, err)
		}
	}

	// Pad channels to equal length
	for _, ch := range study.Channels {
		if len(channelSamples[ch.ChannelID]) < totalSamples {
			padding := make([]int16, totalSamples-len(channelSamples[ch.ChannelID]))
			channelSamples[ch.ChannelID] = append(channelSamples[ch.ChannelID], padding...)
		}
	}

	recStartUs := startTime.UnixMicro()
	for rec := 0; rec < numRecords; rec++ {
		record := make([][]int16, len(study.Channels))
		for i, ch := range study.Channels {
			spr := signals[i].SamplesPerRecord
			start := rec * spr
			end := start + spr
			samples := channelSamples[ch.ChannelID]
			if end > len(samples) {
				end = len(samples)
			}
			slice := make([]int16, spr)
			copy(slice, samples[start:end])
			record[i] = slice
		}
		if err := w.WriteRecord(record); err != nil {
			return nil, fmt.Errorf("write data record %d: %w", rec, err)
		}
	}

	for _, evt := range study.Events {
		onsetUs := evt.Onset - recStartUs
		if onsetUs < 0 {
			onsetUs = 0
		}
		desc := evt.Description
		if desc == "" {
			desc = evt.Code
		}
		if desc == "" {
			continue
		}
		if err := w.WriteAnnotation(onsetUs, evt.Duration, desc); err != nil {
			return nil, fmt.Errorf("write annotation: %w", err)
		}
	}

	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("finalize edf: %w", err)
	}

	return &ExportResult{
		OutputPath:  outputPath,
		NumChannels: len(study.Channels),
		NumRecords:  numRecords,
		NumSamples:  int64(totalSamples),
	}, nil
}

func loadStudySamples(study *common.Study) (map[uint16][]int16, int, error) {
	channelSamples := make(map[uint16][]int16)
	totalSamples := 0

	for _, ref := range study.SSTableFiles {
		reader, err := sstable.NewReader(ref.FilePath)
		if err != nil {
			return nil, 0, fmt.Errorf("open sstable %s: %w", ref.FilePath, err)
		}
		for _, ch := range study.Channels {
			samples, err := reader.ReadChannel(ch.ChannelID)
			if err != nil {
				reader.Close()
				return nil, 0, fmt.Errorf("read channel %d: %w", ch.ChannelID, err)
			}
			channelSamples[ch.ChannelID] = append(channelSamples[ch.ChannelID], samples...)
		}
		reader.Close()
	}

	for _, samples := range channelSamples {
		if totalSamples == 0 || len(samples) > totalSamples {
			totalSamples = len(samples)
		}
	}
	return channelSamples, totalSamples, nil
}
