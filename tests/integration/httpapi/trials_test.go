package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPIQueryTrials(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{})
	require.NoError(t, server.Database.Events().AppendEvents(context.Background(), study.StudyID, []domain.Event{
		{Type: domain.EventTypeStimulus, Onset: 1000, ChannelID: 0xFFFF, Code: "target", TrialID: "t1", Attributes: map[string]string{"condition": "rare"}},
		{Type: domain.EventTypeResponse, Onset: 1600, ChannelID: 0xFFFF, Code: "button_left", TrialID: "t1", Attributes: map[string]string{"correct": "true"}},
		{Type: domain.EventTypeStimulus, Onset: 3000, ChannelID: 0xFFFF, Code: "standard", TrialID: "t2", Attributes: map[string]string{"condition": "common"}},
		{Type: domain.EventTypeResponse, Onset: 3800, ChannelID: 0xFFFF, Code: "button_right", TrialID: "t2", Attributes: map[string]string{"correct": "false"}},
	}))

	rr := makeRequest(t, server, http.MethodGet,
		"/api/v1/studies/"+study.StudyID+"/trials?stimulus_code=target&correct=true", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	var resp struct {
		Count  int            `json:"count"`
		Trials []domain.Trial `json:"trials"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	require.Equal(t, 1, resp.Count)
	require.Len(t, resp.Trials, 1)
	assert.Equal(t, "t1", resp.Trials[0].TrialID)
	assert.Equal(t, "rare", resp.Trials[0].Condition)
	require.NotNil(t, resp.Trials[0].ReactionTimeUS)
	assert.Equal(t, int64(600), *resp.Trials[0].ReactionTimeUS)
}
