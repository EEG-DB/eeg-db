package compress

import "math"

const fallbackSegmentSamples = 250

var segmentDurationSec = 1.0

// SetSegmentDurationSec sets the delta+bitpack segment window in seconds (import/flush path).
func SetSegmentDurationSec(sec float64) {
	if sec > 0 {
		segmentDurationSec = sec
	}
}

// SegmentDurationSec returns the active segment window in seconds.
func SegmentDurationSec() float64 {
	return segmentDurationSec
}

// SegmentSamplesForRate converts sample rate (Hz) and the configured segment duration to a sample count.
func SegmentSamplesForRate(sampleRate float64) int {
	if sampleRate <= 0 {
		return fallbackSegmentSamples
	}
	n := int(math.Round(sampleRate * segmentDurationSec))
	if n < 1 {
		return 1
	}
	return n
}
