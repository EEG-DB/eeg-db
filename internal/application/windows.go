package application

import (
	"context"
	"fmt"
	"math"

	domain "github.com/EEG-DB/eegdb-storage"
)

// SignalWindow specifies a finite, half-open range on one recording's clock.
// Time boundaries are relative to the start of the recording, in microseconds.
type SignalWindow struct {
	StudyID    string   `json:"study_id"`
	Channels   []uint16 `json:"channels"`
	References []uint16 `json:"references,omitempty"`
	Physical   bool     `json:"physical,omitempty"`
	IndexStart *uint64  `json:"idx_start,omitempty"`
	IndexEnd   *uint64  `json:"idx_end,omitempty"`
	StartUS    *int64   `json:"start_us,omitempty"`
	EndUS      *int64   `json:"end_us,omitempty"`
}

// WindowResult keeps the requested bounds even for a partial or empty read.
type WindowResult struct {
	MultiSignalQueryResult
	SampleRate float64  `json:"sample_rate"`
	Labels     []string `json:"labels"`
}

const MaxWindows = 256

// QueryWindows validates the whole batch before reading any signal. Requested
// widths, including gaps, count toward the budgets. Overlapping windows count
// separately because they each perform a read and occupy space in the response.
func QueryWindows(ctx context.Context, studies StudyMetadataReader, signals MultiSignalQueryService,
	windows []SignalWindow, maxSamples, maxReadSamples int) ([]WindowResult, error) {
	if len(windows) == 0 {
		return nil, domain.InvalidArgument("windows is required")
	}
	if len(windows) > MaxWindows {
		return nil, fmt.Errorf("%w: at most %d windows per request", domain.ErrLimitExceeded, MaxWindows)
	}
	definitions := make(map[string]map[uint16]domain.ChannelDef)
	results := make([]WindowResult, len(windows))
	var output, raw uint64
	for i, window := range windows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if window.StudyID == "" || len(window.Channels) == 0 {
			return nil, domain.InvalidArgument("each window requires study_id and channels")
		}
		defs := definitions[window.StudyID]
		if defs == nil {
			study, err := studies.GetStudyMetadata(ctx, window.StudyID)
			if err != nil {
				return nil, fmt.Errorf("windows[%d]: %w", i, err)
			}
			defs = make(map[uint16]domain.ChannelDef, len(study.Channels))
			for _, ch := range study.Channels {
				defs[ch.ChannelID] = ch
			}
			definitions[window.StudyID] = defs
		}
		result, readChannels, err := window.plan(defs)
		if err != nil {
			return nil, fmt.Errorf("windows[%d]: %w", i, err)
		}
		width := result.EndIndex - result.StartIndex
		if err := chargeWindow(&output, width, len(window.Channels), maxSamples, "max_samples"); err != nil {
			return nil, err
		}
		if err := chargeWindow(&raw, width, readChannels, maxReadSamples, "max_read_samples"); err != nil {
			return nil, err
		}
		results[i] = result
	}
	for i, window := range windows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result, err := signals.QuerySignals(ctx, MultiSignalQuery{
			StudyID: window.StudyID, ChannelIDs: window.Channels,
			StartIndex: results[i].StartIndex, EndIndex: results[i].EndIndex,
			Physical: window.Physical, References: window.References, MaxSamples: maxSamples,
		})
		if err != nil {
			return nil, fmt.Errorf("windows[%d]: %w", i, err)
		}
		results[i].MultiSignalQueryResult = result
	}
	return results, nil
}

func chargeWindow(total *uint64, width uint64, channels, limit int, name string) error {
	if limit <= 0 {
		limit = math.MaxInt
	}
	if width > (uint64(limit)-*total)/uint64(channels) {
		return fmt.Errorf("%w: batch exceeds query.%s=%d", domain.ErrLimitExceeded, name, limit)
	}
	*total += width * uint64(channels)
	return nil
}

func (w SignalWindow) plan(defs map[uint16]domain.ChannelDef) (WindowResult, int, error) {
	var result WindowResult
	// Distinct input channels count once even when an output is also a reference.
	seen := make(map[uint16]uint8)
	for group, ids := range [][]uint16{w.Channels, w.References} {
		for _, id := range ids {
			bit := uint8(1 << group)
			if seen[id]&bit != 0 {
				return result, 0, domain.InvalidArgument("duplicate channel or reference")
			}
			seen[id] |= bit
			ch, ok := defs[id]
			if !ok {
				return result, 0, domain.NotFound("channel", fmt.Sprintf("%s/%d", w.StudyID, id))
			}
			if ch.SampleRate <= 0 || math.IsNaN(ch.SampleRate) || math.IsInf(ch.SampleRate, 0) ||
				(result.SampleRate != 0 && result.SampleRate != ch.SampleRate) {
				return result, 0, domain.InvalidArgument("a window requires one common positive sample rate")
			}
			if len(w.References) != 0 && ch.DataType != domain.DataTypeADC_RAW_INT16 {
				return result, 0, domain.InvalidArgument("rereferencing requires int16 channels")
			}
			result.SampleRate = ch.SampleRate
			if group == 0 {
				result.Labels = append(result.Labels, ch.Label)
			}
		}
	}
	switch {
	case w.IndexStart != nil && w.IndexEnd != nil && w.StartUS == nil && w.EndUS == nil:
		result.StartIndex, result.EndIndex = *w.IndexStart, *w.IndexEnd
	case w.StartUS != nil && w.EndUS != nil && w.IndexStart == nil && w.IndexEnd == nil:
		start, end, err := defs[w.Channels[0]].TimeRange(*w.StartUS, *w.EndUS)
		if err != nil {
			return result, 0, domain.InvalidArgument(err.Error())
		}
		result.StartIndex, result.EndIndex = start, end
	default:
		return result, 0, domain.InvalidArgument("supply either idx_start and idx_end or start_us and end_us")
	}
	// QuerySignals interprets zero and MaxUint64 as open ends. Neither is a
	// finite, non-empty batch window.
	if result.EndIndex <= result.StartIndex || result.EndIndex == math.MaxUint64 {
		return result, 0, domain.InvalidArgument("expected a bounded window of at least one sample")
	}
	return result, len(seen), nil
}
