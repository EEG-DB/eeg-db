//go:build cgo

package ingest

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/eegdb/go-edflib"
)

// CreateEDFFileForTest writes a minimal valid EDF file using go-edflib (for tests).
func CreateEDFFileForTest(dir string, numSignals, numRecords, samplesPerRecord int) (string, error) {
	if numSignals <= 0 || numRecords <= 0 || samplesPerRecord <= 0 {
		return "", fmt.Errorf("invalid edf fixture dimensions")
	}
	path := filepath.Join(dir, fmt.Sprintf("test_%d_%d.edf", numSignals, numRecords))
	w, err := edflib.CreateWriter(path, edflib.FileTypeEDFPlus, numSignals)
	if err != nil {
		return "", err
	}
	start := time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC)
	if err := w.SetStartTime(start); err != nil {
		w.Close()
		return "", err
	}
	for i := 0; i < numSignals; i++ {
		if err := w.ConfigureSignal(i, edflib.SignalHeader{
			Label:            fmt.Sprintf("CH%d", i),
			Transducer:       "EEG",
			PhysicalDim:      "uV",
			PhysicalMin:      -500,
			PhysicalMax:      500,
			DigitalMin:       -32768,
			DigitalMax:       32767,
			SamplesPerRecord: samplesPerRecord,
			SampleRate:       float64(samplesPerRecord),
		}); err != nil {
			w.Close()
			return "", err
		}
	}
	for rec := 0; rec < numRecords; rec++ {
		record := make([][]int16, numSignals)
		for ch := 0; ch < numSignals; ch++ {
			samples := make([]int16, samplesPerRecord)
			for s := 0; s < samplesPerRecord; s++ {
				samples[s] = int16((rec*100 + ch*10 + s) % 32768)
			}
			record[ch] = samples
		}
		if err := w.WriteRecord(record); err != nil {
			w.Close()
			return "", err
		}
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	return path, nil
}
