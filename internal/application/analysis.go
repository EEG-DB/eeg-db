package application

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"

	domain "github.com/EEG-DB/eegdb-storage"
)

// PSDParams contains transport-independent Welch PSD options.
type PSDParams struct {
	StartIndex uint64
	EndIndex   uint64
	Physical   bool
	References []uint16
	WindowSec  float64
	Overlap    float64
	FMin       float64
	FMax       float64
}

// PSDChannel contains the analysis result for one channel.
type PSDChannel struct {
	ChannelID   uint16           `json:"channel_id"`
	SampleCount int              `json:"sample_count"`
	Unit        string           `json:"unit"`
	DataType    string           `json:"data_type"`
	PSD         domain.PSDResult `json:"psd"`
}

// ComputePSDChannels loads aligned samples and computes one Welch result per channel.
func ComputePSDChannels(ctx context.Context, signals MultiSignalQueryService, studyID string, study *domain.StudyMetadata, channelIDs []uint16, params PSDParams) ([]PSDChannel, error) {
	for _, channelID := range channelIDs {
		ch, ok := FindChannel(study, channelID)
		if !ok {
			return nil, fmt.Errorf("channel %d not found", channelID)
		}
		if ch.DataType != domain.DataTypeADC_RAW_INT16 {
			return nil, domain.InvalidArgument("psd currently supports int16 channels")
		}
	}
	signalResult, err := signals.QuerySignals(ctx, MultiSignalQuery{
		StudyID: studyID, ChannelIDs: channelIDs,
		StartIndex: params.StartIndex, EndIndex: params.EndIndex,
		Physical: params.Physical, References: params.References,
	})
	if err != nil {
		return nil, err
	}
	results := signalResult.Channels
	channels := make([]PSDChannel, 0, len(results))
	for _, result := range results {
		if len(result.Spans) > 1 {
			return nil, domain.InvalidArgument("PSD requires contiguous samples")
		}
		values, err := ChannelSamplesAsFloat64(result)
		if err != nil {
			return nil, err
		}
		if len(values) < 2 {
			return nil, domain.InvalidArgument("at least two samples are required")
		}
		ch, _ := FindChannel(study, result.ChannelID)
		psd, err := domain.WelchPSD(values, ch.SampleRate, params.WindowSec, params.Overlap, params.FMin, params.FMax)
		if err != nil {
			return nil, &AnalysisValidationError{Cause: err}
		}
		channels = append(channels, PSDChannel{
			ChannelID:   result.ChannelID,
			SampleCount: len(values),
			Unit:        firstValue(result.Unit, channelUnit(ch, params.Physical || len(params.References) > 0)),
			DataType:    firstValue(result.DataType, "int16"),
			PSD:         psd,
		})
	}
	return channels, nil
}

// CommonSampleRate validates that selected channels share one sample rate.
func CommonSampleRate(study *domain.StudyMetadata, channelIDs []uint16) (float64, error) {
	var rate float64
	for _, channelID := range channelIDs {
		channel, ok := FindChannel(study, channelID)
		if !ok {
			return 0, fmt.Errorf("channel %d not found", channelID)
		}
		if channel.SampleRate <= 0 {
			return 0, fmt.Errorf("channel %d sample_rate is required", channelID)
		}
		if rate == 0 {
			rate = channel.SampleRate
		} else if channel.SampleRate != rate {
			return 0, fmt.Errorf("selected channels must share sample_rate")
		}
	}
	return rate, nil
}

// EpochIndexRange converts an absolute time window to sample indexes.
func EpochIndexRange(study *domain.StudyMetadata, startUS, endUS int64, sampleRate float64) (uint64, uint64) {
	originUS := int64(0)
	if !study.RecordStartTime.IsZero() {
		originUS = study.RecordStartTime.UnixMicro()
	}
	relStart, relEnd := startUS-originUS, endUS-originUS
	if relStart < 0 {
		relStart = 0
	}
	if relEnd < 0 {
		relEnd = 0
	}
	start, end, _ := (domain.ChannelDef{SampleRate: sampleRate}).TimeRange(relStart, relEnd)
	return start, end
}

type artifactIndex struct {
	events []domain.Event
	maxEnd []int64
}

func artifactEnd(e domain.Event) int64 {
	if e.Duration <= 0 {
		return e.Onset + 1
	}
	return e.EndUS()
}

func indexArtifacts(events []domain.Event) artifactIndex {
	less := func(i, j int) bool { return events[i].Onset < events[j].Onset }
	if !sort.SliceIsSorted(events, less) {
		events = slices.Clone(events)
		sort.SliceStable(events, less)
	}
	idx := artifactIndex{events: events, maxEnd: make([]int64, len(events))}
	// Long artifacts can contain shorter ones, so raw end times aren't ordered.
	for i, e := range events {
		idx.maxEnd[i] = artifactEnd(e)
		if i > 0 {
			idx.maxEnd[i] = max(idx.maxEnd[i-1], idx.maxEnd[i])
		}
	}
	return idx
}

// The first matching prefix ends at an overlapping artifact. A rejection
// query can therefore stop without copying any events.
func (idx artifactIndex) overlap(start, end int64, reject bool) []domain.Event {
	i := sort.Search(len(idx.maxEnd), func(i int) bool { return idx.maxEnd[i] > start })
	if i >= len(idx.events) || idx.events[i].Onset >= end {
		return nil
	}
	if reject {
		return idx.events[i : i+1]
	}
	var out []domain.Event
	for _, e := range idx.events[i:] {
		if e.Onset >= end {
			break
		}
		if artifactEnd(e) > start {
			out = append(out, e)
		}
	}
	return out
}

// ChannelSamplesAsFloat64 copies supported sample representations to float64.
func ChannelSamplesAsFloat64(result domain.ChannelResult) ([]float64, error) {
	switch {
	case result.Samples.Float64 != nil:
		return append([]float64(nil), result.Samples.Float64...), nil
	case result.Samples.Float32 != nil:
		out := make([]float64, len(result.Samples.Float32))
		for i, sample := range result.Samples.Float32 {
			out[i] = float64(sample)
		}
		return out, nil
	case result.Samples.Int16 != nil:
		out := make([]float64, len(result.Samples.Int16))
		for i, sample := range result.Samples.Int16 {
			out[i] = float64(sample)
		}
		return out, nil
	case result.Samples.Int24 != nil:
		out := make([]float64, len(result.Samples.Int24))
		for i, sample := range result.Samples.Int24 {
			out[i] = float64(sample)
		}
		return out, nil
	case result.Samples.Int64 != nil:
		out := make([]float64, len(result.Samples.Int64))
		for i, sample := range result.Samples.Int64 {
			out[i] = float64(sample)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("sample values are empty")
	}
}

// ApplyBaseline subtracts the mean of the configured relative time range.
func ApplyBaseline(values []float64, startMS, endMS *int64, preMS int64, sampleRate float64) {
	if startMS == nil || endMS == nil || len(values) == 0 {
		return
	}
	pre, _ := windowSamples(preMS, 0, sampleRate)
	start := max(0, pre+int(math.Ceil(float64(*startMS)*sampleRate/1000)))
	end := min(len(values), pre+int(math.Ceil(float64(*endMS)*sampleRate/1000)))
	if end <= start {
		return
	}
	sum := 0.0
	for _, value := range values[start:end] {
		sum += value
	}
	baseline := sum / float64(end-start)
	for i := range values {
		values[i] -= baseline
	}
}

// ERPTimeAxis returns milliseconds relative to the triggering event.
func ERPTimeAxis(preMS int64, samples int, sampleRate float64) []float64 {
	pre, _ := windowSamples(preMS, 0, sampleRate)
	out := make([]float64, samples)
	for i := range out {
		out[i] = float64(i-pre) * 1000 / sampleRate
	}
	return out
}

// ComputeQualityRangeScores scores fixed windows for each selected channel.
func ComputeQualityRangeScores(ctx context.Context, service QualityScoreService, base domain.QueryQualityFilter, channelIDs []uint16, start, end, window, step uint64, limit int) ([]domain.QualityScore, error) {
	if window == 0 || step == 0 {
		return nil, fmt.Errorf("range_samples and range_step must be > 0")
	}
	out := []domain.QualityScore{}
	for rangeStart := start; rangeStart < end; rangeStart += step {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rangeEnd := min(rangeStart+window, end)
		for _, channelID := range channelIDs {
			if len(out) >= limit {
				return nil, fmt.Errorf("too many quality range scores; narrow the range or increase range_step")
			}
			filter := base
			filter.ChannelID = &channelID
			filter.StartIndex = &rangeStart
			filter.EndIndex = &rangeEnd
			score, err := service.QualityScore(ctx, filter)
			if err != nil {
				return nil, err
			}
			out = append(out, score)
		}
		if rangeEnd == end {
			break
		}
	}
	return out, nil
}

func FindChannel(study *domain.StudyMetadata, channelID uint16) (domain.ChannelDef, bool) {
	for _, channel := range study.Channels {
		if channel.ChannelID == channelID {
			return channel, true
		}
	}
	return domain.ChannelDef{}, false
}

func channelUnit(channel domain.ChannelDef, physical bool) string {
	if !physical {
		return "digital"
	}
	if channel.Unit != "" {
		return channel.Unit
	}
	return "uV"
}

func firstValue(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
