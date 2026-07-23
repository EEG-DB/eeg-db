package quality

import (
	"math"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
)

const (
	BasicDetectorAlgorithm = "basic_int16_quality"
	BasicDetectorVersion   = "0.1.0"
)

// DetectorOptions controls the conservative rule-based quality detector.
type DetectorOptions struct {
	WindowSamples      int
	FlatlineMinSamples int
	FlatlineMaxDelta   int16
	SaturationMargin   int16
	SaturationRatio    float64
	HighAmplitudeAbs   int16
	SpikeDeltaAbs      int
	BadChannelRatio    float64
}

// DefaultDetectorOptions returns conservative defaults for raw int16 EEG.
func DefaultDetectorOptions() DetectorOptions {
	return DetectorOptions{
		WindowSamples:      512,
		FlatlineMinSamples: 128,
		FlatlineMaxDelta:   1,
		SaturationMargin:   128,
		SaturationRatio:    0.05,
		HighAmplitudeAbs:   30000,
		SpikeDeltaAbs:      20000,
		BadChannelRatio:    0.30,
	}
}

// DetectInt16Channel detects basic bad-channel and dirty-segment annotations.
func DetectInt16Channel(studyID string, channel common.ChannelDef, startIndex uint64, samples []int16, opts DetectorOptions) []common.QualityAnnotation {
	if len(samples) == 0 {
		return nil
	}
	if opts.WindowSamples <= 0 {
		opts.WindowSamples = len(samples)
	}
	if opts.FlatlineMinSamples <= 0 {
		opts.FlatlineMinSamples = 128
	}
	if opts.SaturationRatio <= 0 {
		opts.SaturationRatio = 0.05
	}
	ch := channel.ChannelID
	var annotations []common.QualityAnnotation

	for offset := 0; offset < len(samples); offset += opts.WindowSamples {
		end := offset + opts.WindowSamples
		if end > len(samples) {
			end = len(samples)
		}
		window := samples[offset:end]
		if len(window) == 0 {
			continue
		}
		spanStart := startIndex + uint64(offset)
		spanEnd := startIndex + uint64(end)
		if flatline, run := isFlatline(window, opts.FlatlineMaxDelta, opts.FlatlineMinSamples); flatline {
			annotations = append(annotations, annotation(studyID, &ch, spanStart, spanEnd, channel.SampleRate, common.QualityTypeFlatline, common.QualitySeverityUnusable, 0.95, map[string]interface{}{
				"longest_run_samples": run,
				"threshold_delta":     opts.FlatlineMaxDelta,
			}))
		}
		if ratio := saturationRatio(window, channel, opts.SaturationMargin); ratio >= opts.SaturationRatio {
			annotations = append(annotations, annotation(studyID, &ch, spanStart, spanEnd, channel.SampleRate, common.QualityTypeSaturation, common.QualitySeverityBad, clamp01(ratio), map[string]interface{}{
				"clipping_ratio": ratio,
				"margin":         opts.SaturationMargin,
				"digital_min":    channel.DigitalMin,
				"digital_max":    channel.DigitalMax,
			}))
		}
		if maxAbs := maxAbsInt16(window); opts.HighAmplitudeAbs > 0 && maxAbs >= int(opts.HighAmplitudeAbs) {
			annotations = append(annotations, annotation(studyID, &ch, spanStart, spanEnd, channel.SampleRate, common.QualityTypeHighAmplitude, common.QualitySeverityWarning, 0.85, map[string]interface{}{
				"max_abs":   maxAbs,
				"threshold": opts.HighAmplitudeAbs,
			}))
		}
		if maxDelta := maxDeltaAbs(window); opts.SpikeDeltaAbs > 0 && maxDelta >= opts.SpikeDeltaAbs {
			annotations = append(annotations, annotation(studyID, &ch, spanStart, spanEnd, channel.SampleRate, common.QualityTypeSpike, common.QualitySeverityWarning, 0.8, map[string]interface{}{
				"max_delta_abs": maxDelta,
				"threshold":     opts.SpikeDeltaAbs,
			}))
		}
	}

	if opts.BadChannelRatio > 0 {
		unusableOrBad := uint64(0)
		for _, a := range annotations {
			if a.Severity == common.QualitySeverityBad || a.Severity == common.QualitySeverityUnusable {
				unusableOrBad += a.EndIndex - a.StartIndex
			}
		}
		ratio := float64(unusableOrBad) / float64(len(samples))
		if ratio >= opts.BadChannelRatio {
			annotations = append(annotations, annotation(studyID, &ch, startIndex, startIndex+uint64(len(samples)), channel.SampleRate, common.QualityTypeBadChannel, common.QualitySeverityBad, clamp01(ratio), map[string]interface{}{
				"bad_segment_ratio": ratio,
				"threshold":         opts.BadChannelRatio,
			}))
		}
	}
	return annotations
}

func annotation(studyID string, channelID *uint16, startIndex, endIndex uint64, sampleRate float64, typ, severity string, confidence float64, metrics map[string]interface{}) common.QualityAnnotation {
	return common.QualityAnnotation{
		StudyID:          studyID,
		ChannelID:        channelID,
		StartIndex:       startIndex,
		EndIndex:         endIndex,
		StartTimeUS:      indexToUS(startIndex, sampleRate),
		EndTimeUS:        indexToUS(endIndex, sampleRate),
		Type:             typ,
		Severity:         severity,
		Confidence:       confidence,
		Source:           common.QualitySourceAuto,
		Algorithm:        BasicDetectorAlgorithm,
		AlgorithmVersion: BasicDetectorVersion,
		Metrics:          metrics,
		CreatedAt:        time.Now().UTC(),
		UpdatedAt:        time.Now().UTC(),
	}
}

func isFlatline(samples []int16, maxDelta int16, minRun int) (bool, int) {
	if len(samples) < minRun {
		return false, 0
	}
	current, longest := 1, 1
	for i := 1; i < len(samples); i++ {
		if absInt(int(samples[i])-int(samples[i-1])) <= int(maxDelta) {
			current++
			if current > longest {
				longest = current
			}
		} else {
			current = 1
		}
	}
	return longest >= minRun, longest
}

func saturationRatio(samples []int16, channel common.ChannelDef, margin int16) float64 {
	minValue, maxValue := int(channel.DigitalMin), int(channel.DigitalMax)
	if minValue == 0 && maxValue == 0 {
		minValue, maxValue = math.MinInt16, math.MaxInt16
	}
	low := minValue + int(margin)
	high := maxValue - int(margin)
	clipped := 0
	for _, sample := range samples {
		value := int(sample)
		if value <= low || value >= high {
			clipped++
		}
	}
	return float64(clipped) / float64(len(samples))
}

func maxAbsInt16(samples []int16) int {
	maxAbs := 0
	for _, sample := range samples {
		value := absInt(int(sample))
		if value > maxAbs {
			maxAbs = value
		}
	}
	return maxAbs
}

func maxDeltaAbs(samples []int16) int {
	maxDelta := 0
	for i := 1; i < len(samples); i++ {
		delta := absInt(int(samples[i]) - int(samples[i-1]))
		if delta > maxDelta {
			maxDelta = delta
		}
	}
	return maxDelta
}

func indexToUS(index uint64, sampleRate float64) int64 {
	if sampleRate <= 0 {
		return 0
	}
	return int64(float64(index) * 1e6 / sampleRate)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
