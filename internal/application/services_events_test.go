package application

import (
	"context"
	"testing"

	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/errdefs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type eventOperationsStub struct {
	EventOperations
	appended []domain.Event
	replaced []domain.Event
	filter   domain.QueryEventsFilter
}

func (s *eventOperationsStub) AppendEvents(_ context.Context, _ string, events []domain.Event) error {
	s.appended = events
	return nil
}

func (s *eventOperationsStub) ReplaceEvents(_ context.Context, _ string, events []domain.Event) error {
	s.replaced = events
	return nil
}

func (s *eventOperationsStub) QueryEvents(_ context.Context, _ string, filter domain.QueryEventsFilter) ([]domain.Event, error) {
	s.filter = filter
	return nil, nil
}

func TestEventServiceOwnsValidationAndNormalization(t *testing.T) {
	operations := &eventOperationsStub{}
	service := NewEventService(operations)

	require.ErrorIs(t, service.AppendEvents(context.Background(), "study", nil), errdefs.ErrInvalidArgument)
	require.NoError(t, service.AppendEvents(context.Background(), "study", []domain.Event{{
		Type:       " MARKER ",
		Code:       " stimulus ",
		Confidence: 1,
	}}))
	require.Len(t, operations.appended, 1)
	assert.Equal(t, domain.EventTypeMarker, operations.appended[0].Type)
	assert.Equal(t, "stimulus", operations.appended[0].Code)
	require.NoError(t, service.ReplaceEvents(context.Background(), "study", []domain.Event{{
		Type: domain.EventTypeMarker, Code: " replacement ",
	}}))
	require.Len(t, operations.replaced, 1)
	assert.Equal(t, "replacement", operations.replaced[0].Code)
	require.NoError(t, service.ReplaceEvents(context.Background(), "study", []domain.Event{}))
	assert.Empty(t, operations.replaced)

	_, err := service.QueryEvents(context.Background(), "study", domain.QueryEventsFilter{
		Type: " STIMULUS ", TrialID: " trial ", Source: " device ",
	})
	require.NoError(t, err)
	assert.Equal(t, domain.EventTypeStimulus, operations.filter.Type)
	assert.Equal(t, "trial", operations.filter.TrialID)
	assert.Equal(t, "device", operations.filter.Source)
}
