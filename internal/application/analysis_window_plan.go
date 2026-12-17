package application

import (
	"context"
	domain "github.com/EEG-DB/eegdb-storage"
	"math"
)

type windowPlan struct {
	study      *domain.StudyMetadata
	query      EpochQuery
	sampleRate float64
	pre, post  int
	artifacts  artifactIndex
}

// visit reads overlapping or adjacent windows together. Bound both the number
// of pending events and the sample buffer, even for unlimited ERP requests.
func (p windowPlan) visit(ctx context.Context, signals MultiSignalQueryService, events []domain.Event, stats *WindowCounts, consume func(EpochWindow) error) (int, error) {
	q := p.query
	limit := 1 << 20
	if q.MaxSamples > 0 {
		limit = min(limit, q.MaxSamples)
	}
	maxWidth := uint64(limit / len(q.Channels))
	group := make([]EpochWindow, 0, min(32, len(events)))
	var start, end uint64
	flush := func() error {
		if len(group) == 0 {
			return nil
		}
		result, err := signals.QuerySignals(ctx, MultiSignalQuery{
			StudyID: q.StudyID, ChannelIDs: q.Channels, Physical: q.Physical, References: q.References,
			StartIndex: start, EndIndex: end, MaxSamples: q.MaxSamples,
		})
		if err != nil {
			return err
		}
		for _, window := range group {
			window.ChannelResults = stats.window(result.Channels, q.Channels, start, window.StartIndex, window.EndIndex)
			if window.ChannelResults == nil {
				continue
			}
			if err := consume(window); err != nil {
				return err
			}
		}
		group = group[:0]
		return nil
	}
	rejected := 0
	for _, event := range events {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		lo, hi, ok := eventWindow(p.study, event.Onset, p.sampleRate, p.pre, p.post)
		if !ok {
			stats.BoundaryCount++
			continue
		}
		startUS, endUS := event.Onset-q.PreMS*1000, event.Onset+q.PostMS*1000
		matches := p.artifacts.overlap(startUS, endUS, q.RejectArtifacts)
		if q.RejectArtifacts && len(matches) > 0 {
			rejected++
			continue
		}
		if err := enforceSampleLimit(hi-lo, len(q.Channels), q.MaxSamples); err != nil {
			return 0, err
		}
		if len(group) > 0 && (lo < start || lo > end || hi-start > maxWidth || len(group) == cap(group)) {
			if err := flush(); err != nil {
				return 0, err
			}
		}
		if len(group) == 0 {
			start, end = lo, hi
		}
		end = max(end, hi)
		group = append(group, EpochWindow{
			Event: event, StartUS: startUS, EndUS: endUS, StartIndex: lo, EndIndex: hi,
			HasArtifact: len(matches) > 0, Artifacts: matches,
		})
	}
	return rejected, flush()
}

// Only accept windows covered by one contiguous span per channel. Offsets
// refer to packed values, so each earlier span contributes only its duration.
func (counts *WindowCounts) window(channels []domain.ChannelResult, ids []uint16, readStart, start, end uint64) []domain.ChannelResult {
	if len(channels) != len(ids) {
		counts.GapCount++
		return nil
	}
	out := make([]domain.ChannelResult, len(ids))
	for i, ch := range channels {
		if ch.ChannelID != ids[i] {
			counts.GapCount++
			return nil
		}
		offset := start - readStart
		if len(ch.Spans) > 0 {
			offset = 0
			covered := false
			for j, span := range ch.Spans {
				if span.End <= start {
					offset += span.End - span.Start
					continue
				}
				if span.Start >= end {
					break
				}
				if span.Start > start || (span.End < end && j+1 < len(ch.Spans) && ch.Spans[j+1].Start < end) {
					counts.GapCount++
					return nil
				}
				offset += start - span.Start
				covered = span.End >= end
				break
			}
			if !covered {
				counts.BoundaryCount++
				return nil
			}
			ch.Spans = []domain.IndexRange{{Start: start, End: end}}
		}
		width := end - start
		if offset > uint64(ch.SampleCount) || width > uint64(ch.SampleCount)-offset {
			counts.BoundaryCount++
			return nil
		}
		values, ok := windowValues(ch.Samples, int(offset), int(offset+width))
		if !ok {
			counts.InvalidCount++
			return nil
		}
		ch.Samples = values
		ch.SampleCount = int(width)
		out[i] = ch
	}
	return out
}

// Retain the typed view. ERP converts each accepted window exactly once,
// copying before baseline correction so overlapping windows stay independent.
func windowValues(samples domain.SampleValues, lo, hi int) (domain.SampleValues, bool) {
	switch v := samples.Values().(type) {
	case []int16:
		if hi <= len(v) {
			return domain.Int16Values(v[lo:hi:hi]), true
		}
	case []int32:
		if hi <= len(v) {
			return domain.Int24Values(v[lo:hi:hi]), true
		}
	case []int64:
		if hi <= len(v) {
			return domain.Int64Values(v[lo:hi:hi]), true
		}
	case []float32:
		if hi <= len(v) {
			return domain.Float32Values(v[lo:hi:hi]), finiteSamples(v[lo:hi])
		}
	case []float64:
		if hi <= len(v) {
			return domain.Float64Values(v[lo:hi:hi]), finiteSamples(v[lo:hi])
		}
	}
	return domain.SampleValues{}, false
}

func finiteSamples[T float32 | float64](values []T) bool {
	for _, v := range values {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return false
		}
	}
	return true
}
