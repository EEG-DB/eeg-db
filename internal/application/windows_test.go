package application

import (
	"context"
	"math"
	"testing"

	domain "github.com/EEG-DB/eegdb-storage"
	"github.com/stretchr/testify/require"
)

func TestQueryWindowsPreflightsEntireBatch(t *testing.T) {
	studies := channelExportStudyStub{study: &domain.StudyMetadata{StudyID: "s", Channels: []domain.ChannelDef{
		{ChannelID: 0, SampleRate: 256, DataType: domain.DataTypeADC_RAW_INT16, PhysicalMin: -32768, PhysicalMax: 32767},
		{ChannelID: 1, SampleRate: 256, DataType: domain.DataTypeADC_RAW_INT16, PhysicalMin: -32768, PhysicalMax: 32767},
		{ChannelID: 2, SampleRate: 500, DataType: domain.DataTypeADC_RAW_INT16},
	}}}
	reader := &multiSignalQueryStub{}
	svc := NewMultiSignalQueryService(studies, reader)
	start, end, huge := uint64(3), uint64(6), uint64(math.MaxUint64-1)
	base := SignalWindow{StudyID: "s", Channels: []uint16{0}, IndexStart: &start, IndexEnd: &end}
	mixed, ref, overflow, duplicate := base, base, base, base
	mixed.Channels = []uint16{1, 2}
	ref.References = []uint16{0, 1}
	overflow.IndexEnd = &huge
	duplicate.References = []uint16{1, 1}
	for _, tc := range []struct {
		last        SignalWindow
		output, raw int
		want        error
	}{
		{base, 5, 0, domain.ErrLimitExceeded},
		{ref, 6, 8, domain.ErrLimitExceeded},
		{mixed, 0, 0, domain.ErrInvalidArgument},
		{duplicate, 0, 0, domain.ErrInvalidArgument},
		{overflow, 10, 0, domain.ErrLimitExceeded},
	} {
		results, err := QueryWindows(t.Context(), studies, svc, []SignalWindow{base, tc.last}, tc.output, tc.raw)
		require.ErrorIs(t, err, tc.want)
		require.Nil(t, results)
		require.Empty(t, reader.requests)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := QueryWindows(ctx, studies, svc, []SignalWindow{base}, 0, 0)
	require.ErrorIs(t, err, context.Canceled)
	_, err = QueryWindows(t.Context(), studies, svc, make([]SignalWindow, MaxWindows+1), 0, 0)
	require.ErrorIs(t, err, domain.ErrLimitExceeded)
	require.Empty(t, reader.requests)
	results, err := QueryWindows(t.Context(), studies, svc, []SignalWindow{base, ref}, 6, 9)
	require.NoError(t, err)
	require.Len(t, reader.requests, 2)
	require.Len(t, results, 2)
	require.Empty(t, results[1].Channels[0].Samples.Float64)
	require.Equal(t, ref.References, results[1].Channels[0].References)
}
