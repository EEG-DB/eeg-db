package common

import "time"

// ChannelDef defines a single channel (256 bytes, EDF-compatible)
type ChannelDef struct {
	Label            string  `json:"label"`                        // 16 bytes
	Type             string  `json:"type"`                         // 16 bytes
	Unit             string  `json:"unit"`                         // 8 bytes
	ChannelID        uint16  `json:"channel_id"`                   // 2 bytes
	DataType         uint8   `json:"data_type"`                    // 1 byte
	Reserved1        uint8   `json:"-"`                            // 1 byte
	Reserved2        uint16  `json:"-"`                            // 2 bytes
	SampleRate       float64 `json:"sample_rate"`                  // Hz
	SamplesPerRecord int     `json:"samples_per_record,omitempty"` // EDF samples per data record
	PhysicalMin      float64 `json:"physical_min"`                 // 8 bytes
	PhysicalMax      float64 `json:"physical_max"`                 // 8 bytes
	DigitalMin       int32   `json:"digital_min"`                  // 4 bytes
	DigitalMax       int32   `json:"digital_max"`                  // 4 bytes
	ScaleFactor      float64 `json:"scale_factor"`                 // 8 bytes
	Offset           float64 `json:"offset"`                       // 8 bytes
	Transducer       string  `json:"transducer"`                   // 80 bytes
	Prefilter        string  `json:"prefilter"`                    // 80 bytes
}

// IndexRange represents a sample index interval
type IndexRange struct {
	Start uint64 `json:"start"`
	End   uint64 `json:"end"`
}

// SampleCount calculates expected samples for a channel
type SampleCount struct {
	ChannelID  uint16
	NumSamples int
}

// ColumnChunk represents uncompressed data for a channel in a block.
// Set the slice field that matches DataType.
type ColumnChunk struct {
	ChannelID  uint16
	DataType   uint8
	StartIndex uint64  // Starting sample index for this chunk (first sample's index)
	Timestamps []int64 // Deprecated: use StartIndex for implicit timestamps

	Samples   []int16   // DataTypeADC_RAW_INT16
	Samples24 []int32   // DataTypeADC_RAW_INT24 (24-bit values, sign-extended in int32)
	Float32   []float32 // DataTypeFLOAT32
	Float64   []float64 // DataTypeFLOAT64
	Int64     []int64   // DataTypeINT64
	Events    []Event   // DataTypeEVENT
}

// ColumnChunkCount returns the number of elements in the chunk for index accounting.
func ColumnChunkCount(chunk ColumnChunk) int {
	switch chunk.DataType {
	case DataTypeADC_RAW_INT16:
		return len(chunk.Samples)
	case DataTypeADC_RAW_INT24:
		return len(chunk.Samples24)
	case DataTypeFLOAT32:
		return len(chunk.Float32)
	case DataTypeFLOAT64:
		return len(chunk.Float64)
	case DataTypeINT64:
		return len(chunk.Int64)
	case DataTypeEVENT:
		return len(chunk.Events)
	default:
		return 0
	}
}

// Event represents a discrete event
type Event struct {
	Onset       int64  // us since epoch
	Duration    int64  // us, 0 = instantaneous
	ChannelID   uint16 // 0xFFFF = global
	Code        string
	Description string
}

// StudyAttrs holds searchable attributes
type StudyAttrs struct {
	Lab                   string            `json:"lab,omitempty"`
	PrincipalInvestigator string            `json:"pi,omitempty"`
	DeviceType            string            `json:"device_type,omitempty"`
	DeviceSerial          string            `json:"device_serial,omitempty"`
	SamplingRate          string            `json:"sampling_rate,omitempty"`
	Paradigm              string            `json:"paradigm,omitempty"`
	Population            string            `json:"population,omitempty"`
	Condition             string            `json:"condition,omitempty"`
	Session               string            `json:"session,omitempty"`
	EthicsApproval        string            `json:"ethics_approval,omitempty"`
	Custom                map[string]string `json:"custom,omitempty"`
}

// ToMap flattens StudyAttrs to a single map
func (sa StudyAttrs) ToMap() map[string]string {
	m := make(map[string]string)
	if sa.Lab != "" {
		m["lab"] = sa.Lab
	}
	if sa.PrincipalInvestigator != "" {
		m["pi"] = sa.PrincipalInvestigator
	}
	if sa.DeviceType != "" {
		m["device_type"] = sa.DeviceType
	}
	if sa.DeviceSerial != "" {
		m["device_serial"] = sa.DeviceSerial
	}
	if sa.SamplingRate != "" {
		m["sampling_rate"] = sa.SamplingRate
	}
	if sa.Paradigm != "" {
		m["paradigm"] = sa.Paradigm
	}
	if sa.Population != "" {
		m["population"] = sa.Population
	}
	if sa.Condition != "" {
		m["condition"] = sa.Condition
	}
	if sa.Session != "" {
		m["session"] = sa.Session
	}
	if sa.EthicsApproval != "" {
		m["ethics_approval"] = sa.EthicsApproval
	}
	for k, v := range sa.Custom {
		m[k] = v
	}
	return m
}

// SSTableRef references a physical SSTable file
type SSTableRef struct {
	FilePath   string     `json:"file_path"`
	ShardID    string     `json:"shard_id"`
	IndexRange IndexRange `json:"index_range"`
	NumBlocks  int        `json:"num_blocks"`
	DataSize   int64      `json:"data_size"`
	Level      int        `json:"level"`                // 0=L0 flush, 1=L1 compact, ...
	RemoteKey  string     `json:"remote_key,omitempty"` // cold tier object key (S3/local cold dir)
	CreatedAt  time.Time  `json:"created_at,omitempty"`
	Tombstone  bool       `json:"tombstone,omitempty"`
}

// SourceFileMetadata records provenance for an imported source file.
type SourceFileMetadata struct {
	OriginalName    string    `json:"original_name,omitempty"`
	SourceURI       string    `json:"source_uri,omitempty"`
	StoredPath      string    `json:"stored_path,omitempty"`
	Format          string    `json:"format,omitempty"`
	SHA256          string    `json:"sha256,omitempty"`
	SizeBytes       int64     `json:"size_bytes,omitempty"`
	ModifiedAt      time.Time `json:"modified_at,omitempty"`
	ImportedAt      time.Time `json:"imported_at,omitempty"`
	ImportedBy      string    `json:"imported_by,omitempty"`
	SoftwareVersion string    `json:"software_version,omitempty"`
}

// QueryEventsFilter filters study events by time/channel/code.
type QueryEventsFilter struct {
	StartUS    int64
	EndUS      int64
	ChannelID  *uint16
	CodePrefix string
}

// Study represents a single EEG recording entity
type Study struct {
	StudyID             string              `json:"study_id"`
	Name                string              `json:"name"`
	CreatedAt           time.Time           `json:"created_at"`
	Attributes          StudyAttrs          `json:"attributes"`
	StartIndex          uint64              `json:"start_index"`
	EndIndex            uint64              `json:"end_index"`
	NumSamples          int64               `json:"num_samples"`
	SubjectID           string              `json:"subject_id"`
	PatientID           string              `json:"patient_id"`
	Channels            []ChannelDef        `json:"channels"`
	SSTableFiles        []SSTableRef        `json:"sstable_files"`
	Events              []Event             `json:"events,omitempty"`
	DataRecordDurSec    float64             `json:"data_record_dur_sec,omitempty"`   // EDF data record duration (seconds)
	RecordStartTime     time.Time           `json:"record_start_time,omitempty"`     // EDF recording start (UTC)
	SourceFileFormat    string              `json:"source_file_format,omitempty"`    // edf|edfplus|bdf|bdfplus (from EDFlib, not extension)
	SourceFormatWarning string              `json:"source_format_warning,omitempty"` // set when extension mismatches content
	SourceFile          *SourceFileMetadata `json:"source_file,omitempty"`
}
