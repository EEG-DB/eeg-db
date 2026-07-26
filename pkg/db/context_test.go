package db

import (
	"context"
	"testing"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/stretchr/testify/require"
)

func TestCanceledContextStopsLongOperationsBeforeWork(t *testing.T) {
	database := openTestDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := database.CheckWithOptionsContext(ctx, application.CheckOptions{})
	require.ErrorIs(t, err, context.Canceled)

	_, err = database.QueryChannelsByIndexContext(ctx, "missing", []uint16{0}, 0, 1, false, nil)
	require.ErrorIs(t, err, context.Canceled)

	err = database.CompactStudyContext(ctx, "missing")
	require.ErrorIs(t, err, context.Canceled)

	_, err = database.ImportEDFWithSourceContext(ctx, "missing.edf", domain.StudyAttrs{}, nil)
	require.ErrorIs(t, err, context.Canceled)
}
