package compress

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSegmentSamplesForRate(t *testing.T) {
	SetSegmentDurationSec(1.0)
	assert.Equal(t, 250, SegmentSamplesForRate(250))
	assert.Equal(t, 512, SegmentSamplesForRate(512))
	assert.Equal(t, 250, SegmentSamplesForRate(0))

	SetSegmentDurationSec(0.5)
	assert.Equal(t, 125, SegmentSamplesForRate(250))
	SetSegmentDurationSec(1.0)
}
