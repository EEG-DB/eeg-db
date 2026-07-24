package quality

import (
	"math"
	"strings"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/query"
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
	LineFrequency      float64
	LineNoiseWarnRatio float64
	LineNoiseBadRatio  float64
	LineNoiseBandHz    float64
	HighFreqMinHz      float64
	HighFreqMaxHz      float64
	HighFreqWarnRatio  float64
	HighFreqBadRatio   float64
	BlinkAmplitudeUV   float64
	BlinkLowFreqRatio  float64
	BlinkChannels      []string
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
		LineFrequency:      50,
		LineNoiseWarnRatio: 3,
		LineNoiseBadRatio:  6,
		LineNoiseBandHz:    1,
		HighFreqMinHz:      30,
		HighFreqMaxHz:      100,
		HighFreqWarnRatio:  0.5,
		HighFreqBadRatio:   1.0,
		BlinkAmplitudeUV:   150,
		BlinkLowFreqRatio:  2.5,
		BlinkChannels:      []string{"fp1", "fp2", "fpz", "af3", "af4", "af7", "af8", "fz"},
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
		frequencyAnnotations := detectFrequencyIssues(studyID, channel, spanStart, spanEnd, window, opts)
		annotations = append(annotations, frequencyAnnotations...)
		if blink, metrics := detectBlinkLike(channel, window, opts); blink {
			annotations = append(annotations, annotation(studyID, &ch, spanStart, spanEnd, channel.SampleRate, common.QualityTypeEyeBlink, common.QualitySeverityBad, 0.85, metrics))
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

func detectFrequencyIssues(studyID string, channel common.ChannelDef, startIndex, endIndex uint64, samples []int16, opts DetectorOptions) []common.QualityAnnotation {
	if channel.SampleRate <= 0 || len(samples) < 4 {
		return nil
	}
	values := int16ToFloat64(samples, channel)
	psd, err := query.WelchPSD(values, channel.SampleRate, float64(len(samples))/channel.SampleRate, 0, 0, channel.SampleRate/2)
	if err != nil {
		return nil
	}
	ch := channel.ChannelID
	var annotations []common.QualityAnnotation
	if opts.LineFrequency > 0 && opts.LineNoiseWarnRatio > 0 {
		band := opts.LineNoiseBandHz
		if band <= 0 {
			band = 1
		}
		linePower := integrateRange(psd.Frequencies, psd.Power, opts.LineFrequency-band, opts.LineFrequency+band)
		left := integrateRange(psd.Frequencies, psd.Power, opts.LineFrequency-5*band, opts.LineFrequency-2*band)
		right := integrateRange(psd.Frequencies, psd.Power, opts.LineFrequency+2*band, opts.LineFrequency+5*band)
		neighborPower := left + right
		if neighborPower > 0 {
			ratio := linePower / neighborPower
			severity := ""
			confidence := clamp01(ratio / math.Max(opts.LineNoiseBadRatio, opts.LineNoiseWarnRatio))
			if ratio >= opts.LineNoiseBadRatio {
				severity = common.QualitySeverityBad
			} else if ratio >= opts.LineNoiseWarnRatio {
				severity = common.QualitySeverityWarning
			}
			if severity != "" {
				annotations = append(annotations, annotation(studyID, &ch, startIndex, endIndex, channel.SampleRate, common.QualityTypeLineNoise, severity, confidence, map[string]interface{}{
					"line_freq":        opts.LineFrequency,
					"line_power":       linePower,
					"neighbor_power":   neighborPower,
					"line_noise_ratio": ratio,
				}))
			}
		}
	}
	if opts.HighFreqMinHz > 0 && opts.HighFreqWarnRatio > 0 {
		highMax := opts.HighFreqMaxHz
		nyquist := channel.SampleRate / 2
		if highMax <= 0 || highMax > nyquist {
			highMax = nyquist
		}
		highPower := integrateRange(psd.Frequencies, psd.Power, opts.HighFreqMinHz, highMax)
		eegPower := integrateRange(psd.Frequencies, psd.Power, 1, math.Min(30, nyquist))
		if eegPower > 0 && highMax > opts.HighFreqMinHz {
			ratio := highPower / eegPower
			severity := ""
			confidence := clamp01(ratio / math.Max(opts.HighFreqBadRatio, opts.HighFreqWarnRatio))
			if ratio >= opts.HighFreqBadRatio {
				severity = common.QualitySeverityBad
			} else if ratio >= opts.HighFreqWarnRatio {
				severity = common.QualitySeverityWarning
			}
			if severity != "" {
				annotations = append(annotations, annotation(studyID, &ch, startIndex, endIndex, channel.SampleRate, common.QualityTypeHighFreqNoise, severity, confidence, map[string]interface{}{
					"high_freq_min_hz": opts.HighFreqMinHz,
					"high_freq_max_hz": highMax,
					"high_freq_power":  highPower,
					"eeg_power":        eegPower,
					"emg_ratio":        ratio,
				}))
			}
		}
	}
	return annotations
}

func detectBlinkLike(channel common.ChannelDef, samples []int16, opts DetectorOptions) (bool, map[string]interface{}) {
	if opts.BlinkAmplitudeUV <= 0 || opts.BlinkLowFreqRatio <= 0 || !isBlinkCandidateChannel(channel, opts.BlinkChannels) {
		return false, nil
	}
	values := int16ToFloat64(samples, channel)
	if len(values) < 4 || channel.SampleRate <= 0 {
		return false, nil
	}
	minV, maxV := values[0], values[0]
	for _, v := range values[1:] {
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	peakToPeak := maxV - minV
	if peakToPeak < opts.BlinkAmplitudeUV {
		return false, nil
	}
	psd, err := query.WelchPSD(values, channel.SampleRate, float64(len(values))/channel.SampleRate, 0, 0, math.Min(40, channel.SampleRate/2))
	if err != nil {
		return false, nil
	}
	low := integrateRange(psd.Frequencies, psd.Power, 0.5, 4)
	mid := integrateRange(psd.Frequencies, psd.Power, 4, 30)
	if mid <= 0 {
		return false, nil
	}
	ratio := low / mid
	if ratio < opts.BlinkLowFreqRatio {
		return false, nil
	}
	return true, map[string]interface{}{
		"peak_to_peak_uv": peakToPeak,
		"low_freq_power":  low,
		"mid_freq_power":  mid,
		"low_freq_ratio":  ratio,
		"channel_label":   channel.Label,
	}
}

func int16ToFloat64(samples []int16, channel common.ChannelDef) []float64 {
	if channel.PhysicalMin == 0 && channel.PhysicalMax == 0 {
		out := make([]float64, len(samples))
		for i, sample := range samples {
			out[i] = float64(sample)
		}
		return out
	}
	return common.Int16SamplesToPhysical(samples, channel.PhysicalMin, channel.PhysicalMax)
}

func integrateRange(freqs, power []float64, fmin, fmax float64) float64 {
	if fmax <= fmin {
		return 0
	}
	total := 0.0
	for i, f := range freqs {
		if f < fmin || f >= fmax {
			continue
		}
		width := 1.0
		if len(freqs) > 1 {
			if i == 0 {
				width = freqs[1] - freqs[0]
			} else {
				width = freqs[i] - freqs[i-1]
			}
		}
		total += power[i] * width
	}
	return total
}

func isBlinkCandidateChannel(channel common.ChannelDef, labels []string) bool {
	label := strings.ToLower(strings.TrimSpace(channel.Label))
	if label == "" {
		return false
	}
	for _, candidate := range labels {
		if label == strings.ToLower(strings.TrimSpace(candidate)) {
			return true
		}
	}
	return false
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
