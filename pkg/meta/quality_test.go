package meta

import (
	"testing"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoreQualityAnnotationsAndSummaries(t *testing.T) {
	store := openTestStore(t)
	study := makeTestStudy("quality_001")
	require.NoError(t, store.Create(study))

	ch := uint16(0)
	stored, err := store.AddQualityAnnotation(common.QualityAnnotation{
		StudyID:    study.StudyID,
		ChannelID:  &ch,
		StartIndex: 10,
		EndIndex:   20,
		Type:       common.QualityTypeFlatline,
		Severity:   common.QualitySeverityUnusable,
		Source:     common.QualitySourceManual,
		Metrics: map[string]interface{}{
			"variance": 0,
		},
	})
	require.NoError(t, err)
	assert.NotZero(t, stored.ID)
	_, err = store.AddQualityAnnotation(common.QualityAnnotation{
		StudyID:    study.StudyID,
		StartIndex: 15,
		EndIndex:   25,
		Type:       common.QualityTypeDropout,
		Severity:   common.QualitySeverityBad,
		Source:     common.QualitySourceManual,
	})
	require.NoError(t, err)

	start, end := uint64(0), uint64(30)
	got, err := store.QueryQualityAnnotations(common.QueryQualityFilter{
		StudyID:    study.StudyID,
		ChannelID:  &ch,
		StartIndex: &start,
		EndIndex:   &end,
	})
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, common.QualityTypeFlatline, got[0].Type)
	assert.Equal(t, float64(0), got[0].Metrics["variance"])

	summaries, err := store.QualitySummaries(study.StudyID)
	require.NoError(t, err)
	require.Len(t, summaries, 2)
	assert.Equal(t, common.QualitySeverityUnusable, summaries[0].WorstSeverity)
	assert.Equal(t, 1, summaries[0].UnusableCount)
}
