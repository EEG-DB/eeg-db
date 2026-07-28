package db

import (
	"fmt"
	"sync"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
)

var processCodecConfig struct {
	once               sync.Once
	segmentDurationSec float64
}

// configureSegmentDuration initializes the codec's process-global setting
// exactly once. Per-database changes would race and make encoded output depend
// on which database opened most recently, so later databases must agree.
func configureSegmentDuration(segmentDurationSec float64) error {
	processCodecConfig.once.Do(func() {
		processCodecConfig.segmentDurationSec = segmentDurationSec
		eegcodec.SetSegmentDurationSec(segmentDurationSec)
	})
	if processCodecConfig.segmentDurationSec != segmentDurationSec {
		return fmt.Errorf(
			"segment duration is process-wide: configured %.6g, requested %.6g",
			processCodecConfig.segmentDurationSec,
			segmentDurationSec,
		)
	}
	return nil
}
