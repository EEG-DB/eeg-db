package query

// ChannelResult holds samples returned for one channel.
type ChannelResult struct {
	ChannelID   uint16      `json:"channel_id"`
	SampleCount int         `json:"sample_count"`
	DataType    string      `json:"data_type"`
	Unit        string      `json:"unit,omitempty"`
	References  []uint16    `json:"references,omitempty"`
	Samples     interface{} `json:"samples"`
}
