package meta

import (
	"context"
	"testing"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoreQualityAnnotationsAndSummaries(t *testing.T) {
	store := openTestStore(t)
	study := makeTestStudy("quality_001")
	require.NoError(t, store.Create(context.Background(), study))

	ch := uint16(0)
	stored, err := store.AddQualityAnnotation(context.Background(), domain.QualityAnnotation{
		StudyID:    study.StudyID,
		ChannelID:  &ch,
		StartIndex: 10,
		EndIndex:   20,
		Type:       domain.QualityTypeFlatline,
		Severity:   domain.QualitySeverityUnusable,
		Source:     domain.QualitySourceManual,
		Metrics: map[string]interface{}{
			"variance": 0,
		},
	})

	require.NoError(t, err)
	assert.NotZero(t, stored.ID)
	_, err = store.AddQualityAnnotation(context.Background(), domain.QualityAnnotation{
		StudyID:    study.StudyID,
		StartIndex: 15,
		EndIndex:   25,
		Type:       domain.QualityTypeDropout,
		Severity:   domain.QualitySeverityBad,
		Source:     domain.QualitySourceManual,
	})

	require.NoError(t, err)

	start, end := uint64(0), uint64(30)
	got, err := store.QueryQualityAnnotations(context.Background(), domain.QueryQualityFilter{
		StudyID:    study.StudyID,
		ChannelID:  &ch,
		StartIndex: &start,
		EndIndex:   &end,
	})

	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, domain.QualityTypeFlatline, got[0].Type)
	assert.Equal(t, float64(0), got[0].Metrics["variance"])

	summaries, err := store.QualitySummaries(context.Background(), study.StudyID)
	require.NoError(t, err)
	require.Len(t, summaries, 2)
	assert.Equal(t, domain.QualitySeverityUnusable, summaries[0].WorstSeverity)
	assert.Equal(t, 1, summaries[0].UnusableCount)
}
