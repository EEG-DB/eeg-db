package common

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestStudyAttrsToMapEmpty(t *testing.T) {
	attrs := StudyAttrs{}
	m := attrs.ToMap()
	assert.Empty(t, m)
}

func TestStudyAttrsToMapPartial(t *testing.T) {
	attrs := StudyAttrs{
		Lab:         "test-lab",
		DeviceType:  "EEG",
		Paradigm:    "resting",
		Custom:      map[string]string{"key1": "val1", "key2": "val2"},
	}
	m := attrs.ToMap()
	assert.Equal(t, "test-lab", m["lab"])
	assert.Equal(t, "EEG", m["device_type"])
	assert.Equal(t, "resting", m["paradigm"])
	assert.Equal(t, "val1", m["key1"])
	assert.Equal(t, "val2", m["key2"])
	// Empty fields should not appear
	assert.NotContains(t, m, "pi")
	assert.NotContains(t, m, "device_serial")
}

func TestStudyAttrsToMapAllFields(t *testing.T) {
	attrs := StudyAttrs{
		Lab:                "lab1",
		PrincipalInvestigator: "dr-smith",
		DeviceType:         "EEG",
		DeviceSerial:       "SN-123",
		SamplingRate:       "1000Hz",
		Paradigm:           "visual",
		Population:         "adults",
		Condition:          "healthy",
		Session:            "session-1",
		EthicsApproval:     "EA-2024-001",
		Custom:             map[string]string{"custom1": "value1"},
	}
	m := attrs.ToMap()
	assert.Len(t, m, 11)
	assert.Equal(t, "lab1", m["lab"])
	assert.Equal(t, "dr-smith", m["pi"])
	assert.Equal(t, "EEG", m["device_type"])
	assert.Equal(t, "SN-123", m["device_serial"])
	assert.Equal(t, "1000Hz", m["sampling_rate"])
	assert.Equal(t, "visual", m["paradigm"])
	assert.Equal(t, "adults", m["population"])
	assert.Equal(t, "healthy", m["condition"])
	assert.Equal(t, "session-1", m["session"])
	assert.Equal(t, "EA-2024-001", m["ethics_approval"])
	assert.Equal(t, "value1", m["custom1"])
}

func TestTimeRangeDurationMs(t *testing.T) {
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2024, 1, 1, 0, 0, 5, 500000000, time.UTC) // 5.5 seconds
	tr := TimeRange{Start: start, End: end}
	assert.Equal(t, int64(5500), tr.DurationMs())
}

func TestTimeRangeDurationMsZero(t *testing.T) {
	tr := TimeRange{}
	assert.Equal(t, int64(0), tr.DurationMs())
}

func TestTimeRangeDurationMsNegative(t *testing.T) {
	start := time.Date(2024, 1, 1, 0, 0, 10, 0, time.UTC)
	end := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	tr := TimeRange{Start: start, End: end}
	assert.Equal(t, int64(-10000), tr.DurationMs())
}

func TestEventBasic(t *testing.T) {
	evt := Event{
		Onset:      1000000, // 1 second in us
		Duration:   500000,  // 0.5 second
		ChannelID:  1,
		Code:       "STIM_START",
		Description: "Stimulus started",
	}
	assert.Equal(t, int64(1000000), evt.Onset)
	assert.Equal(t, int64(500000), evt.Duration)
	assert.Equal(t, uint16(1), evt.ChannelID)
	assert.Equal(t, "STIM_START", evt.Code)
}

func TestEventGlobal(t *testing.T) {
	evt := Event{
		Onset:     2000000,
		ChannelID: 0xFFFF, // global event
		Code:      "MARKER",
	}
	assert.Equal(t, uint16(0xFFFF), evt.ChannelID)
	assert.Equal(t, int64(0), evt.Duration) // instantaneous
}

func TestSampleCount(t *testing.T) {
	sc := SampleCount{
		ChannelID:  5,
		NumSamples: 1000,
	}
	assert.Equal(t, uint16(5), sc.ChannelID)
	assert.Equal(t, 1000, sc.NumSamples)
}

func TestColumnChannelBasic(t *testing.T) {
	ch := ColumnChunk{
		ChannelID: 1,
		DataType:  DataTypeADC_RAW_INT16,
		Samples:   []int16{100, 200, 300},
	}
	assert.Equal(t, uint16(1), ch.ChannelID)
	assert.Equal(t, uint8(DataTypeADC_RAW_INT16), ch.DataType)
	assert.Len(t, ch.Samples, 3)
	assert.Equal(t, int16(100), ch.Samples[0])
}

func TestColumnChunkWithTimestamps(t *testing.T) {
	ch := ColumnChunk{
		ChannelID:  2,
		DataType:   DataTypeADC_RAW_INT16,
		Samples:    []int16{100, 200},
		Timestamps: []int64{1000000, 2000000},
	}
	assert.Len(t, ch.Timestamps, 2)
	assert.Equal(t, int64(1000000), ch.Timestamps[0])
}

func TestColumnChunkEvents(t *testing.T) {
	ch := ColumnChunk{
		ChannelID: 0,
		DataType:  DataTypeEVENT,
		Events: []Event{
			{Onset: 1000000, Code: "EVT1"},
			{Onset: 2000000, Code: "EVT2"},
		},
	}
	assert.Len(t, ch.Events, 2)
	assert.Equal(t, "EVT1", ch.Events[0].Code)
	assert.Equal(t, "EVT2", ch.Events[1].Code)
}

func TestChannelDefBasic(t *testing.T) {
	ch := ChannelDef{
		Label:       "Cz",
		Type:        "EEG",
		Unit:        "uV",
		ChannelID:   10,
		SampleRate:  256.0,
		PhysicalMin: -500.0,
		PhysicalMax: 500.0,
		DigitalMin:  -32768,
		DigitalMax:  32767,
	}
	assert.Equal(t, "Cz", ch.Label)
	assert.Equal(t, "EEG", ch.Type)
	assert.Equal(t, "uV", ch.Unit)
	assert.Equal(t, uint16(10), ch.ChannelID)
	assert.Equal(t, 256.0, ch.SampleRate)
}

func TestSSTableRefBasic(t *testing.T) {
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2024, 1, 1, 1, 0, 0, 0, time.UTC)
	ref := SSTableRef{
		FilePath:  "/data/study1.sst",
		ShardID:   "shard-001",
		TimeRange: TimeRange{Start: start, End: end},
		NumBlocks: 10,
		DataSize:  1024000,
	}
	assert.Equal(t, "/data/study1.sst", ref.FilePath)
	assert.Equal(t, "shard-001", ref.ShardID)
	assert.Equal(t, 10, ref.NumBlocks)
	assert.Equal(t, int64(1024000), ref.DataSize)
	assert.Equal(t, start, ref.TimeRange.Start)
}

func TestStudyBasic(t *testing.T) {
	now := time.Now().UTC()
	study := Study{
		StudyID:   "study-001",
		Name:      "Test Study",
		CreatedAt: now,
		StartTime: now,
		EndTime:   now.Add(time.Hour),
		Duration:  3600000,
		SubjectID: "SUB-001",
		PatientID: "PAT-001",
		Attributes: StudyAttrs{
			Lab: "lab1",
		},
		Channels: []ChannelDef{
			{Label: "Cz", ChannelID: 1},
			{Label: "Fz", ChannelID: 2},
		},
	}
	assert.Equal(t, "study-001", study.StudyID)
	assert.Equal(t, "Test Study", study.Name)
	assert.Len(t, study.Channels, 2)
	assert.Equal(t, "lab1", study.Attributes.Lab)
}
