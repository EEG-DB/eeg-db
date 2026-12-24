package bootstrap

import (
	storageapi "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/EEG-DB/eeg-db/pkg/config"
	"github.com/EEG-DB/eeg-db/pkg/logging"
)

// ApplyLogging configures the process-wide logger from validated application
// configuration.
func ApplyLogging(cfg config.Config) {
	settings := logging.DefaultLogSettings()
	settings.Level = logging.ParseLevel(cfg.Logging.Level)
	if cfg.Logging.PerfEnabled != nil {
		settings.PerfEnabled = *cfg.Logging.PerfEnabled
	}
	if cfg.Logging.PerfVerbose != nil {
		settings.PerfVerbose = *cfg.Logging.PerfVerbose
	}
	if cfg.Logging.SlowThresholdMS > 0 {
		settings.SlowThresholdMS = cfg.Logging.SlowThresholdMS
	}
	logging.Init(logging.LogConfig{
		Level:  settings.Level,
		Format: cfg.Logging.Format,
	})
	logging.ApplyLogSettings(settings)
}

// InitCluster configures process-wide identifiers that must be initialized
// before opening the database.
func InitCluster(cfg config.Config) error {
	return storageapi.InitStudyIDGenerator(cfg.Cluster.SnowflakeNodeID)
}
