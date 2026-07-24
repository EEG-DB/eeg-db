package db

import (
	"fmt"
	"strconv"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/quality"
)

// AddQualityAnnotation stores a manual/imported quality annotation.
func (db *DB) AddQualityAnnotation(annotation common.QualityAnnotation) (common.QualityAnnotation, error) {
	db.opMu.RLock()
	defer db.opMu.RUnlock()
	if _, err := db.store.Get(annotation.StudyID); err != nil {
		return common.QualityAnnotation{}, err
	}
	stored, err := db.store.AddQualityAnnotation(annotation)
	if err != nil {
		return common.QualityAnnotation{}, err
	}
	db.auditLog.Log("quality_annotation_add", annotation.StudyID, map[string]interface{}{
		"id":       stored.ID,
		"type":     stored.Type,
		"severity": stored.Severity,
		"source":   stored.Source,
	})
	return stored, nil
}

// QueryQualityAnnotations returns quality annotations for a study/range.
func (db *DB) QueryQualityAnnotations(filter common.QueryQualityFilter) ([]common.QualityAnnotation, error) {
	if _, err := db.store.Get(filter.StudyID); err != nil {
		return nil, err
	}
	return db.store.QueryQualityAnnotations(filter)
}

// QualitySummaries returns study-level and channel-level quality rollups.
func (db *DB) QualitySummaries(studyID string) ([]common.QualitySummary, error) {
	if _, err := db.store.Get(studyID); err != nil {
		return nil, err
	}
	return db.store.QualitySummaries(studyID)
}

// ScanQuality runs the built-in conservative detector over int16 channels and
// stores its automatic annotations for this detector version.
func (db *DB) ScanQuality(studyID string, opts quality.DetectorOptions) (common.QualityScanReport, error) {
	db.opMu.RLock()
	defer db.opMu.RUnlock()

	study, err := db.store.Get(studyID)
	if err != nil {
		return common.QualityScanReport{}, err
	}
	if opts.WindowSamples == 0 {
		opts = quality.DefaultDetectorOptions()
	}

	var annotations []common.QualityAnnotation
	scanned := 0
	for _, channel := range study.Channels {
		if channel.DataType != 0 && channel.DataType != common.DataTypeADC_RAW_INT16 {
			continue
		}
		endIndex := study.EndIndex
		if endIndex == 0 {
			endIndex = ^uint64(0)
		}
		samples, err := db.QueryChannelByIndex(studyID, channel.ChannelID, study.StartIndex, endIndex)
		if err != nil {
			return common.QualityScanReport{}, fmt.Errorf("scan channel %d: %w", channel.ChannelID, err)
		}
		if len(samples) == 0 {
			continue
		}
		scanned++
		annotations = append(annotations, quality.DetectInt16Channel(studyID, channel, study.StartIndex, samples, opts)...)
	}

	if err := db.store.ReplaceAutoQualityAnnotations(studyID, quality.BasicDetectorAlgorithm, quality.BasicDetectorVersion, annotations); err != nil {
		return common.QualityScanReport{}, err
	}
	artifactEvents := qualityAnnotationsToArtifactEvents(annotations)
	if err := db.ReplaceEventsBySource(studyID, common.EventSourceFromQuality, artifactEvents); err != nil {
		return common.QualityScanReport{}, err
	}
	summaries, err := db.store.QualitySummaries(studyID)
	if err != nil {
		return common.QualityScanReport{}, err
	}
	db.auditLog.Log("quality_scan", studyID, map[string]interface{}{
		"algorithm":         quality.BasicDetectorAlgorithm,
		"algorithm_version": quality.BasicDetectorVersion,
		"scanned_channels":  scanned,
		"annotations":       len(annotations),
		"artifact_events":   len(artifactEvents),
	})
	return common.QualityScanReport{
		StudyID:          studyID,
		Algorithm:        quality.BasicDetectorAlgorithm,
		AlgorithmVersion: quality.BasicDetectorVersion,
		ScannedChannels:  scanned,
		Annotations:      annotations,
		Summaries:        summaries,
	}, nil
}

func qualityAnnotationsToArtifactEvents(annotations []common.QualityAnnotation) []common.Event {
	events := make([]common.Event, 0, len(annotations))
	for _, annotation := range annotations {
		if annotation.StartTimeUS == 0 && annotation.EndTimeUS == 0 {
			continue
		}
		duration := annotation.EndTimeUS - annotation.StartTimeUS
		if duration <= 0 {
			continue
		}
		channelID := uint16(0xFFFF)
		if annotation.ChannelID != nil {
			channelID = *annotation.ChannelID
		}
		attrs := map[string]string{
			"quality_type":      annotation.Type,
			"quality_severity":  annotation.Severity,
			"algorithm":         annotation.Algorithm,
			"algorithm_version": annotation.AlgorithmVersion,
			"start_index":       strconv.FormatUint(annotation.StartIndex, 10),
			"end_index":         strconv.FormatUint(annotation.EndIndex, 10),
		}
		if annotation.ID > 0 {
			attrs["quality_annotation_id"] = strconv.FormatInt(annotation.ID, 10)
		}
		events = append(events, common.Event{
			EventID:     fmt.Sprintf("quality:%s:%s:%d:%d:%d", annotation.Algorithm, annotation.Type, channelID, annotation.StartIndex, annotation.EndIndex),
			Type:        common.EventTypeArtifact,
			Onset:       annotation.StartTimeUS,
			Duration:    duration,
			ChannelID:   channelID,
			Code:        annotation.Type,
			Description: annotation.Severity,
			Source:      common.EventSourceFromQuality,
			Confidence:  annotation.Confidence,
			Attributes:  attrs,
		})
	}
	return events
}
