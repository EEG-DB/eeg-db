package ingest

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/sstable"
)

// EDFExporter exports EEGDB Study data back to EDF format
type EDFExporter struct{}

// NewEDFExporter creates a new EDF exporter
func NewEDFExporter() *EDFExporter {
	return &EDFExporter{}
}

// ExportResult contains the result of an export operation
type ExportResult struct {
	OutputPath string
	NumChannels int
	NumRecords  int
	NumSamples  int64
}

// Export writes a Study's data to an EDF file.
// It reads all SSTable files for the study and writes them in EDF format.
func (exp *EDFExporter) Export(study *common.Study, outputPath string) (*ExportResult, error) {
	if len(study.Channels) == 0 {
		return nil, fmt.Errorf("study has no channels")
	}
	if len(study.SSTableFiles) == 0 {
		return nil, fmt.Errorf("study has no SSTable files")
	}

	// Read all samples for all channels from SSTables
	channelSamples := make(map[uint16][]int16)
	var minTime int64 = 0
	var totalSamplesPerChannel int

	for _, ref := range study.SSTableFiles {
		reader, err := sstable.NewReader(ref.FilePath)
		if err != nil {
			return nil, fmt.Errorf("open sstable %s: %w", ref.FilePath, err)
		}

		// Track min sample index from header
		hdr := reader.Header()
		if minTime == 0 || int64(hdr.MinIndex) < minTime {
			minTime = int64(hdr.MinIndex)
		}

		for _, ch := range study.Channels {
			samples, err := reader.ReadChannel(ch.ChannelID)
			if err != nil {
				reader.Close()
				return nil, fmt.Errorf("read channel %d from %s: %w", ch.ChannelID, ref.FilePath, err)
			}
			channelSamples[ch.ChannelID] = append(channelSamples[ch.ChannelID], samples...)
		}
		reader.Close()
	}

	// Determine total samples per channel (all channels should have same count)
	for _, samples := range channelSamples {
		if totalSamplesPerChannel == 0 {
			totalSamplesPerChannel = len(samples)
		} else if len(samples) != totalSamplesPerChannel {
			// Channels may have different sample counts if some are missing in SSTable
			// Use the maximum
			if len(samples) > totalSamplesPerChannel {
				totalSamplesPerChannel = len(samples)
			}
		}
	}

	if totalSamplesPerChannel == 0 {
		return nil, fmt.Errorf("no samples found for export")
	}

	// Use first channel's sample rate to determine samples per record
	// EDF data record duration = 1 second
	durationOfRecord := 1.0
	samplesPerRecord := 1
	if len(study.Channels) > 0 {
		samplesPerRecord = int(study.Channels[0].SampleRate * durationOfRecord)
		if samplesPerRecord < 1 {
			samplesPerRecord = 1
		}
	}

	numRecords := totalSamplesPerChannel / samplesPerRecord
	if totalSamplesPerChannel%samplesPerRecord != 0 {
		numRecords++ // Partial last record
	}

	// Pad shorter channels with zeros
	for _, ch := range study.Channels {
		if len(channelSamples[ch.ChannelID]) < totalSamplesPerChannel {
			padding := make([]int16, totalSamplesPerChannel-len(channelSamples[ch.ChannelID]))
			channelSamples[ch.ChannelID] = append(channelSamples[ch.ChannelID], padding...)
		}
	}

	// Create output file
	file, err := os.Create(outputPath)
	if err != nil {
		return nil, fmt.Errorf("create edf file: %w", err)
	}
	defer file.Close()

	// Write main header (256 bytes)
	// For EDF export, use current time as start time (sample indices don't map to real time)
	startTime := time.Now().UTC()

	numSignals := len(study.Channels)
	headerSize := 256 + numSignals*256

	mainHeader := make([]byte, 256)
	copy(mainHeader[0:8], padEDFString("0", 8))                                    // Version
	copy(mainHeader[8:88], padEDFString(study.PatientID, 80))                      // Patient ID
	copy(mainHeader[88:168], padEDFString(study.StudyID, 80))                      // Recording ID
	copy(mainHeader[168:176], padEDFString(startTime.Format("02.01.06"), 8))       // Start date
	copy(mainHeader[176:184], padEDFString(startTime.Format("15.04.05"), 8))       // Start time
	copy(mainHeader[184:192], padEDFString(fmt.Sprintf("%d", headerSize), 8))      // Header size
	copy(mainHeader[192:236], padEDFString("", 44))                                // Reserved (44 bytes)
	copy(mainHeader[236:244], padEDFString(fmt.Sprintf("%d", numRecords), 8))      // Number of data records
	copy(mainHeader[244:252], padEDFString(fmt.Sprintf("%d", int(durationOfRecord)), 8)) // Duration of record
	copy(mainHeader[252:256], padEDFString(fmt.Sprintf("%d", numSignals), 4))      // Number of signals

	if _, err := file.Write(mainHeader); err != nil {
		return nil, fmt.Errorf("write main header: %w", err)
	}

	// Write signal headers (field-by-field layout)
	sigHeaderSize := numSignals * 256
	sigBuf := make([]byte, 0, sigHeaderSize)

	// Labels (ns x 16)
	for _, ch := range study.Channels {
		sigBuf = append(sigBuf, padEDFString(ch.Label, 16)...)
	}
	// Transducers (ns x 80)
	for _, ch := range study.Channels {
		sigBuf = append(sigBuf, padEDFString(ch.Transducer, 80)...)
	}
	// Physical dimension (ns x 8)
	for _, ch := range study.Channels {
		sigBuf = append(sigBuf, padEDFString(ch.Unit, 8)...)
	}
	// Physical min (ns x 8)
	for _, ch := range study.Channels {
		sigBuf = append(sigBuf, padEDFString(fmt.Sprintf("%d", int(ch.PhysicalMin)), 8)...)
	}
	// Physical max (ns x 8)
	for _, ch := range study.Channels {
		sigBuf = append(sigBuf, padEDFString(fmt.Sprintf("%d", int(ch.PhysicalMax)), 8)...)
	}
	// Digital min (ns x 8)
	for _, ch := range study.Channels {
		sigBuf = append(sigBuf, padEDFString(fmt.Sprintf("%d", ch.DigitalMin), 8)...)
	}
	// Digital max (ns x 8)
	for _, ch := range study.Channels {
		sigBuf = append(sigBuf, padEDFString(fmt.Sprintf("%d", ch.DigitalMax), 8)...)
	}
	// Prefilter (ns x 80)
	for _, ch := range study.Channels {
		sigBuf = append(sigBuf, padEDFString(ch.Prefilter, 80)...)
	}
	// Samples per record (ns x 8)
	for _, ch := range study.Channels {
		spr := int(ch.SampleRate * durationOfRecord)
		if spr < 1 {
			spr = 1
		}
		sigBuf = append(sigBuf, padEDFString(fmt.Sprintf("%d", spr), 8)...)
	}
	// Reserved (ns x 32)
	for range study.Channels {
		sigBuf = append(sigBuf, make([]byte, 32)...)
	}

	if _, err := file.Write(sigBuf); err != nil {
		return nil, fmt.Errorf("write signal header: %w", err)
	}

	// Write data records (interleaved: record by record, channel by channel, sample by sample)
	for rec := 0; rec < numRecords; rec++ {
		for _, ch := range study.Channels {
			samples := channelSamples[ch.ChannelID]
			startSample := rec * samplesPerRecord
			endSample := startSample + samplesPerRecord
			if endSample > len(samples) {
				endSample = len(samples)
			}

			for s := startSample; s < endSample; s++ {
				val := samples[s]
				if _, err := file.Write([]byte{byte(val), byte(val >> 8)}); err != nil {
					return nil, fmt.Errorf("write sample: %w", err)
				}
			}
		}
	}

	return &ExportResult{
		OutputPath:  outputPath,
		NumChannels: numSignals,
		NumRecords:  numRecords,
		NumSamples:  int64(totalSamplesPerChannel),
	}, nil
}

// padEDFString pads a string with spaces to the right to reach the target length.
// EDF uses ASCII space padding.
func padEDFString(s string, length int) []byte {
	buf := make([]byte, length)
	copy(buf, s)
	for i := len(s); i < length; i++ {
		buf[i] = ' '
	}
	return buf
}

// parseEDFString is the reverse of padEDFString for reading back
func parseEDFString(data []byte) string {
	return strings.TrimSpace(string(data))
}

// parseEDFInt parses an EDF integer field
func parseEDFInt(data []byte) int {
	v, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return v
}
