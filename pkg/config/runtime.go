package config

import (
	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/logging"
)

// ApplyLogging applies the logging section to the process-wide logging runtime.
// The application bootstrap is responsible for deciding when to call it.
func (c *Config) ApplyLogging() {
	s := logging.DefaultLogSettings()
	s.Level = logging.ParseLevel(c.Logging.Level)
	if c.Logging.PerfEnabled != nil {
		s.PerfEnabled = *c.Logging.PerfEnabled
	}
	if c.Logging.PerfVerbose != nil {
		s.PerfVerbose = *c.Logging.PerfVerbose
	}
	if c.Logging.SlowThresholdMS > 0 {
		s.SlowThresholdMS = c.Logging.SlowThresholdMS
	}
	logging.Init(logging.LogConfig{
		Level:  s.Level,
		Format: c.Logging.Format,
	})
	logging.ApplyLogSettings(s)
}

// InitCluster configures the process-wide snowflake study ID generator.
// The application bootstrap is responsible for deciding when to call it.
func (c *Config) InitCluster() error {
	return common.InitIDGenerator(c.Cluster.SnowflakeNodeID)
}
