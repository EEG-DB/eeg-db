package db

import (
	"context"
	"testing"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/maintenance"
	"github.com/stretchr/testify/require"
)

func TestCanceledContextStopsLongOperationsBeforeWork(t *testing.T) {
	database := openTestDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := database.CheckWithOptions(ctx, maintenance.CheckOptions{})
	require.ErrorIs(t, err, context.Canceled)

	_, err = database.QueryChannelsByIndex(ctx, "missing", []uint16{0}, 0, 1, false, nil)
	require.ErrorIs(t, err, context.Canceled)

	_, err = database.QueryChannelByIndex(ctx, "missing", 0, 0, 1)
	require.ErrorIs(t, err, context.Canceled)

	err = database.CreateStudy(ctx, &domain.Study{})
	require.ErrorIs(t, err, context.Canceled)

	err = database.WriteSample(ctx, "missing", 0, 0, 0)
	require.ErrorIs(t, err, context.Canceled)

	_, err = database.QueryEvents(ctx, "missing", domain.QueryEventsFilter{})
	require.ErrorIs(t, err, context.Canceled)

	_, err = database.QualityScore(ctx, domain.QueryQualityFilter{})
	require.ErrorIs(t, err, context.Canceled)

	err = database.CompactStudy(ctx, "missing")
	require.ErrorIs(t, err, context.Canceled)

	_, err = database.ImportEDFWithSource(ctx, "missing.edf", domain.StudyAttrs{}, nil)
	require.ErrorIs(t, err, context.Canceled)
}
