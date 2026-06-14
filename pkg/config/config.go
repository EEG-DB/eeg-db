package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/eegdb/eegdb/pkg/coldstorage"
	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/compress"
	"github.com/eegdb/eegdb/pkg/db"
	"gopkg.in/yaml.v3"
)

// Config is the root EEGDB configuration file schema.
type Config struct {
	Server       ServerConfig       `yaml:"server"`
	Storage      StorageConfig      `yaml:"storage"`
	GC           GCConfig           `yaml:"gc"`
	ColdStorage  ColdStorageConfig  `yaml:"cold_storage"`
	Auth         AuthConfig         `yaml:"auth"`
	Cluster      ClusterConfig      `yaml:"cluster"`
	Logging      LoggingConfig      `yaml:"logging"`
}

type ServerConfig struct {
	HTTPPort     int    `yaml:"http_port"`
	TCPPort      int    `yaml:"tcp_port"`
	ReadTimeout  string `yaml:"read_timeout"`
	WriteTimeout string `yaml:"write_timeout"`
}

type StorageConfig struct {
	DataDir            string `yaml:"data_dir"`
	MemTableSize       int64  `yaml:"memtable_size"`
	BlockDurationMs        uint32 `yaml:"block_duration_ms"`         // max flush block span (ms)
	ImportBlockDurationMs  uint32 `yaml:"import_block_duration_ms"`  // max import block span (ms)
	MaxBlockDurationMs     uint32 `yaml:"max_block_duration_ms"`     // alias for block_duration_ms
	ImportMaxBlockDurationMs uint32 `yaml:"import_max_block_duration_ms"` // alias for import_block_duration_ms
	FlushInterval          string `yaml:"flush_interval"`
	CompactionInterval string `yaml:"compaction_interval"`
	// Secondary block codecs (DESIGN §6.1): lz4 | zstd | best
	FlushBlockCodec    string `yaml:"flush_block_codec"`
	ImportBlockCodec   string `yaml:"import_block_codec"`
	CompactBlockCodec    string  `yaml:"compact_block_codec"`
	ImportLossyCodec     string  `yaml:"import_lossy_codec"` // none | dwt | dct (transform-based lossy)
	SegmentDurationSec   float64 `yaml:"segment_duration_sec"` // delta+bitpack window (seconds)
	RingBufferWindowMs   int     `yaml:"ring_buffer_window_ms"` // 0 = disabled
}

type ColdStorageConfig struct {
	Enabled      bool   `yaml:"enabled"`
	Provider     string `yaml:"provider"` // local | s3
	OffloadLevel int    `yaml:"offload_level"`
	LocalDir     string `yaml:"local_dir"`
	S3           S3StorageConfig `yaml:"s3"`
}

type S3StorageConfig struct {
	Bucket    string `yaml:"bucket"`
	Region    string `yaml:"region"`
	Prefix    string `yaml:"prefix"`
	Endpoint  string `yaml:"endpoint"`
	AccessKey string `yaml:"access_key"`
	SecretKey string `yaml:"secret_key"`
}

type AuthConfig struct {
	Enabled bool `yaml:"enabled"`
}

type GCConfig struct {
	Interval       string `yaml:"interval"`
	GracePeriod    string `yaml:"grace_period"`
	RetentionDays  int    `yaml:"retention_days"` // 0 = disabled
}

type ClusterConfig struct {
	SnowflakeNodeID int64 `yaml:"snowflake_node_id"`
}

type LoggingConfig struct {
	Level           string `yaml:"level"`
	Format          string `yaml:"format"`
	PerfEnabled     *bool  `yaml:"perf_enabled"`
	PerfVerbose     *bool  `yaml:"perf_verbose"`
	SlowThresholdMS int64  `yaml:"slow_threshold_ms"`
}

// Default returns production-friendly defaults (same as db.DefaultOptions + server defaults).
func Default() Config {
	def := db.DefaultOptions()
	perfOn := true
	perfVerbose := false
	cfg := Config{
		Server: ServerConfig{
			HTTPPort:     8080,
			TCPPort:      8081,
			ReadTimeout:  "30s",
			WriteTimeout: "30s",
		},
		Storage: StorageConfig{
			DataDir:               def.DataDir,
			MemTableSize:          def.MemTableSize,
			BlockDurationMs:       def.BlockDurationMs,
			ImportBlockDurationMs: common.DefaultImportBlockDurationMs,
			SegmentDurationSec:    common.DefaultSegmentDurationSec,
			FlushInterval:         "5m",
			CompactionInterval:    "1h",
		},
		GC: GCConfig{
			Interval:    "1h",
			GracePeriod: "24h",
		},
		Cluster: ClusterConfig{
			SnowflakeNodeID: 1,
		},
		Logging: LoggingConfig{
			Level:           "info",
			Format:          "text",
			PerfEnabled:     &perfOn,
			PerfVerbose:     &perfVerbose,
			SlowThresholdMS: 100,
		},
	}
	applyEnvDefaults(&cfg)
	return cfg
}

func applyEnvDefaults(cfg *Config) {
	if v := os.Getenv(common.EnvLogLevel); v != "" {
		cfg.Logging.Level = strings.ToLower(strings.TrimSpace(v))
	}
	if v := os.Getenv(common.EnvLogFormat); v != "" {
		cfg.Logging.Format = strings.ToLower(strings.TrimSpace(v))
	}
	if v := os.Getenv(common.EnvPerfEnabled); v != "" {
		if b, ok := parseBool(v); ok {
			cfg.Logging.PerfEnabled = &b
		}
	}
	if v := os.Getenv(common.EnvPerfVerbose); v != "" {
		if b, ok := parseBool(v); ok {
			cfg.Logging.PerfVerbose = &b
		}
	}
	if v := os.Getenv(common.EnvSlowMS); v != "" {
		if ms, err := strconv.ParseInt(v, 10, 64); err == nil && ms >= 0 {
			cfg.Logging.SlowThresholdMS = ms
		}
	}
}

func parseBool(v string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true, true
	case "0", "false", "no", "off":
		return false, true
	default:
		return false, false
	}
}

func validLogLevel(level string) bool {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug", "info", "warn", "warning", "error":
		return true
	default:
		return false
	}
}

// Load reads and validates a YAML config file.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	cfg := Default()
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) validate() error {
	if c.Server.HTTPPort <= 0 || c.Server.HTTPPort > 65535 {
		return fmt.Errorf("server.http_port must be 1-65535")
	}
	if c.Server.TCPPort <= 0 || c.Server.TCPPort > 65535 {
		return fmt.Errorf("server.tcp_port must be 1-65535")
	}
	if c.Storage.DataDir == "" {
		return fmt.Errorf("storage.data_dir is required")
	}
	if c.Storage.MemTableSize <= 0 {
		return fmt.Errorf("storage.memtable_size must be positive")
	}
	if c.Storage.BlockDurationMs == 0 {
		c.Storage.BlockDurationMs = common.DefaultBlockDurationMs
	}
	if c.Cluster.SnowflakeNodeID < 0 || c.Cluster.SnowflakeNodeID > 1023 {
		return fmt.Errorf("cluster.snowflake_node_id must be 0–1023")
	}
	if _, err := parseNonNegativeDuration(c.Storage.FlushInterval, "storage.flush_interval"); err != nil {
		return err
	}
	if _, err := parseNonNegativeDuration(c.Storage.CompactionInterval, "storage.compaction_interval"); err != nil {
		return err
	}
	if _, err := parseNonNegativeDuration(c.GC.Interval, "gc.interval"); err != nil {
		return err
	}
	if _, err := parseNonNegativeDuration(c.GC.GracePeriod, "gc.grace_period"); err != nil {
		return err
	}
	if _, err := parseNonNegativeDuration(c.Server.ReadTimeout, "server.read_timeout"); err != nil {
		return err
	}
	if _, err := parseNonNegativeDuration(c.Server.WriteTimeout, "server.write_timeout"); err != nil {
		return err
	}
	if c.Logging.Level != "" && !validLogLevel(c.Logging.Level) {
		return fmt.Errorf("logging.level must be debug, info, warn, or error")
	}
	if c.Logging.Format != "" && c.Logging.Format != "text" && c.Logging.Format != "json" {
		return fmt.Errorf("logging.format must be text or json")
	}
	return nil
}

func parseDuration(s, field string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", field, err)
	}
	return d, nil
}

func parseNonNegativeDuration(s, field string) (time.Duration, error) {
	d, err := parseDuration(s, field)
	if err != nil {
		return 0, err
	}
	if d < 0 {
		return 0, fmt.Errorf("%s must be non-negative", field)
	}
	return d, nil
}

// DBOptions converts storage + gc sections to db.Options.
func (c *Config) DBOptions() (db.Options, error) {
	flush, err := parseNonNegativeDuration(c.Storage.FlushInterval, "storage.flush_interval")
	if err != nil {
		return db.Options{}, err
	}
	gcInt, err := parseNonNegativeDuration(c.GC.Interval, "gc.interval")
	if err != nil {
		return db.Options{}, err
	}
	gcGrace, err := parseNonNegativeDuration(c.GC.GracePeriod, "gc.grace_period")
	if err != nil {
		return db.Options{}, err
	}
	compactInt, err := parseNonNegativeDuration(c.Storage.CompactionInterval, "storage.compaction_interval")
	if err != nil {
		return db.Options{}, err
	}
	flushCodec, err := parseBlockCodecOr(c.Storage.FlushBlockCodec, compress.BlockCodecLZ4, "storage.flush_block_codec")
	if err != nil {
		return db.Options{}, err
	}
	importCodec, err := parseBlockCodecOr(c.Storage.ImportBlockCodec, compress.BlockCodecBest, "storage.import_block_codec")
	if err != nil {
		return db.Options{}, err
	}
	compactCodec, err := parseBlockCodecOr(c.Storage.CompactBlockCodec, compress.BlockCodecZstd, "storage.compact_block_codec")
	if err != nil {
		return db.Options{}, err
	}
	lossyCodec, err := parseLossyCodecOr(c.Storage.ImportLossyCodec, compress.LossyCodecNone, "storage.import_lossy_codec")
	if err != nil {
		return db.Options{}, err
	}
	flushMaxMs := c.Storage.MaxBlockDurationMs
	if flushMaxMs == 0 {
		flushMaxMs = c.Storage.BlockDurationMs
	}
	importBlockMs := c.Storage.ImportBlockDurationMs
	if importBlockMs == 0 {
		importBlockMs = c.Storage.ImportMaxBlockDurationMs
	}
	if importBlockMs == 0 {
		importBlockMs = flushMaxMs
	}
	return db.Options{
		DataDir:               c.Storage.DataDir,
		MemTableSize:          c.Storage.MemTableSize,
		BlockDurationMs:       flushMaxMs,
		ImportBlockDurationMs: importBlockMs,
		FlushInterval:         flush,
		GCInterval:            gcInt,
		GCGracePeriod:         gcGrace,
		RetentionDays:         c.GC.RetentionDays,
		CompactionInterval:    compactInt,
		FlushBlockCodec:       flushCodec,
		ImportBlockCodec:      importCodec,
		CompactBlockCodec:     compactCodec,
		ImportLossyCodec:      lossyCodec,
		SegmentDurationSec:    segmentDurationOrDefault(c.Storage.SegmentDurationSec),
		RingBufferWindowMs:    c.Storage.RingBufferWindowMs,
		ColdStorage: db.ColdStorageOptions{
			Enabled:      c.ColdStorage.Enabled,
			Provider:     c.ColdStorage.Provider,
			LocalDir:     coldLocalDir(c),
			OffloadLevel: coldOffloadLevel(c),
			S3: coldstorage.S3Config{
				Bucket:    c.ColdStorage.S3.Bucket,
				Region:    c.ColdStorage.S3.Region,
				Prefix:    c.ColdStorage.S3.Prefix,
				Endpoint:  c.ColdStorage.S3.Endpoint,
				AccessKey: c.ColdStorage.S3.AccessKey,
				SecretKey: c.ColdStorage.S3.SecretKey,
			},
		},
		AuthEnabled: c.Auth.Enabled,
	}, nil
}

func coldLocalDir(c *Config) string {
	if c.ColdStorage.LocalDir != "" {
		return c.ColdStorage.LocalDir
	}
	if c.Storage.DataDir != "" {
		return c.Storage.DataDir + "/cold"
	}
	return "./data/cold"
}

func coldOffloadLevel(c *Config) int {
	if c.ColdStorage.OffloadLevel > 0 {
		return c.ColdStorage.OffloadLevel
	}
	return 2
}

func parseLossyCodecOr(s string, def compress.LossyCodec, field string) (compress.LossyCodec, error) {
	if s == "" {
		return def, nil
	}
	c, err := compress.ParseLossyCodec(s)
	if err != nil {
		return def, fmt.Errorf("%s: %w", field, err)
	}
	return c, nil
}

func segmentDurationOrDefault(sec float64) float64 {
	if sec <= 0 {
		return common.DefaultSegmentDurationSec
	}
	return sec
}

func parseBlockCodecOr(s string, def compress.BlockCodec, field string) (compress.BlockCodec, error) {
	if s == "" {
		return def, nil
	}
	c, err := compress.ParseBlockCodec(s)
	if err != nil {
		return def, fmt.Errorf("%s: %w", field, err)
	}
	return c, nil
}

// HTTPServerSettings builds HTTP server timing and port settings.
func (c *Config) HTTPServerSettings(port int) (HTTPServerSettings, error) {
	read, err := parseNonNegativeDuration(c.Server.ReadTimeout, "server.read_timeout")
	if err != nil {
		return HTTPServerSettings{}, err
	}
	write, err := parseNonNegativeDuration(c.Server.WriteTimeout, "server.write_timeout")
	if err != nil {
		return HTTPServerSettings{}, err
	}
	if port == 0 {
		port = c.Server.HTTPPort
	}
	return HTTPServerSettings{
		Port:         port,
		ReadTimeout:  read,
		WriteTimeout: write,
	}, nil
}

// HTTPServerSettings is passed to api.NewServer.
type HTTPServerSettings struct {
	Port         int
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
}

// ApplyLogging configures slog and runtime perf settings from the logging section.
func (c *Config) ApplyLogging() {
	s := common.DefaultLogSettings()
	s.Level = common.ParseLevel(c.Logging.Level)
	if c.Logging.PerfEnabled != nil {
		s.PerfEnabled = *c.Logging.PerfEnabled
	}
	if c.Logging.PerfVerbose != nil {
		s.PerfVerbose = *c.Logging.PerfVerbose
	}
	if c.Logging.SlowThresholdMS > 0 {
		s.SlowThresholdMS = c.Logging.SlowThresholdMS
	}
	common.Init(common.LogConfig{
		Level:  s.Level,
		Format: c.Logging.Format,
	})
	common.ApplyLogSettings(s)
}

// InitCluster configures the snowflake study ID generator.
func (c *Config) InitCluster() error {
	return common.InitIDGenerator(c.Cluster.SnowflakeNodeID)
}

// SetVerbose forces debug logging (CLI -v).
func (c *Config) SetVerbose(verbose bool) {
	if !verbose {
		return
	}
	s := common.GetLogSettings()
	s.Level = slog.LevelDebug
	common.ApplyLogSettings(s)
	common.SetLevel(slog.LevelDebug)
}

// Overrides applies CLI flag values over the config file.
// Use FlushInterval >= 0 to override; negative means leave config unchanged.
type Overrides struct {
	DataDir       string
	HTTPPort      int
	TCPPort       int
	FlushInterval time.Duration // >= 0 overrides storage.flush_interval
}

func (c *Config) ApplyOverrides(o Overrides) error {
	if o.DataDir != "" {
		c.Storage.DataDir = o.DataDir
	}
	if o.HTTPPort != 0 {
		c.Server.HTTPPort = o.HTTPPort
	}
	if o.TCPPort != 0 {
		c.Server.TCPPort = o.TCPPort
	}
	if o.FlushInterval >= 0 {
		c.Storage.FlushInterval = o.FlushInterval.String()
	}
	return c.validate()
}
