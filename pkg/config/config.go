package config

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/ipallow"
	"gopkg.in/yaml.v3"
)

const MaxAccessTokenTTL = 24 * time.Hour

// Config is the root EEGDB configuration file schema.
type Config struct {
	Server      ServerConfig      `yaml:"server"`
	Storage     StorageConfig     `yaml:"storage"`
	Query       QueryConfig       `yaml:"query"`
	GC          GCConfig          `yaml:"gc"`
	ColdStorage ColdStorageConfig `yaml:"cold_storage"`
	Auth        AuthConfig        `yaml:"auth"`
	Cluster     ClusterConfig     `yaml:"cluster"`
	Logging     LoggingConfig     `yaml:"logging"`
	Diagnostics DiagnosticsConfig `yaml:"diagnostics"`
	Audit       AuditConfig       `yaml:"audit"`
}

type ServerConfig struct {
	HTTPEnabled  bool     `yaml:"http_enabled"`
	TCPEnabled   bool     `yaml:"tcp_enabled"`
	HTTPPort     int      `yaml:"http_port"`
	TCPPort      int      `yaml:"tcp_port"`
	ReadTimeout  string   `yaml:"read_timeout"`
	WriteTimeout string   `yaml:"write_timeout"`
	AllowedIPs   []string `yaml:"allowed_ips"`
	TLSCertFile  string   `yaml:"tls_cert_file"`
	TLSKeyFile   string   `yaml:"tls_key_file"`
}

type StorageConfig struct {
	DataDir       string `yaml:"data_dir"`
	MemTableSize  int64  `yaml:"memtable_size"`
	MemTableCount int    `yaml:"memtable_count"`
	// YAML keys retain their legacy spelling for configuration compatibility.
	MaxWindowDurationMs       uint32 `yaml:"max_block_duration_ms"`        // max realtime storage-window span (ms)
	ImportMaxWindowDurationMs uint32 `yaml:"import_max_block_duration_ms"` // max import storage-window span (ms)
	ImportAutoWindowDuration  bool   `yaml:"import_auto_block_duration"`   // auto-select 10/30/60-second EDF windows
	FlushInterval             string `yaml:"flush_interval"`
	CompactionInterval        string `yaml:"compaction_interval"`
	CompactionTargetFileSize  int64  `yaml:"compaction_target_file_size"`
	// Secondary block codecs (DESIGN §6.1): lz4 | zstd | best
	FlushBlockCodec                 string  `yaml:"flush_block_codec"`
	ImportBlockCodec                string  `yaml:"import_block_codec"`
	CompactBlockCodec               string  `yaml:"compact_block_codec"`
	CompactL2BlockCodec             string  `yaml:"compact_l2_block_codec"`
	ImportBestPolicy                string  `yaml:"import_best_policy"`
	CompactL2BestPolicy             string  `yaml:"compact_l2_best_policy"`
	CompressionCandidateConcurrency int     `yaml:"compression_candidate_concurrency"`
	ImportLossyCodec                string  `yaml:"import_lossy_codec"`    // none | dwt | dct | uv1 | uv0.1 | uv0.01 | uv0.001
	SegmentDurationSec              float64 `yaml:"segment_duration_sec"`  // delta+bitpack window (seconds)
	RingBufferWindowMs              int     `yaml:"ring_buffer_window_ms"` // 0 = disabled
}

type QueryConfig struct {
	MaxSamples    int    `yaml:"max_samples"`    // 0 = unlimited
	MaxConcurrent int    `yaml:"max_concurrent"` // 0 = unlimited
	Timeout       string `yaml:"timeout"`        // 0 = disabled
}

type ColdStorageConfig struct {
	Enabled      bool            `yaml:"enabled"`
	Provider     string          `yaml:"provider"` // local | s3
	OffloadLevel int             `yaml:"offload_level"`
	LocalDir     string          `yaml:"local_dir"`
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
	Enabled        bool   `yaml:"enabled"`
	AccessTokenTTL string `yaml:"access_token_ttl"`
}

type GCConfig struct {
	Interval      string `yaml:"interval"`
	GracePeriod   string `yaml:"grace_period"`
	RetentionDays int    `yaml:"retention_days"` // 0 = disabled
}

type ClusterConfig struct {
	SnowflakeNodeID int64 `yaml:"snowflake_node_id"`
}

type LoggingConfig struct {
	Level           string          `yaml:"level"`
	Format          string          `yaml:"format"`
	PerfEnabled     *bool           `yaml:"perf_enabled"`
	PerfVerbose     *bool           `yaml:"perf_verbose"`
	SlowThresholdMS int64           `yaml:"slow_threshold_ms"`
	AccessLog       AccessLogConfig `yaml:"access_log"`
}

type AccessLogConfig struct {
	Enabled      bool   `yaml:"enabled"`
	Path         string `yaml:"path"`
	IncludeQuery bool   `yaml:"include_query"`
}

type DiagnosticsConfig struct {
	MetricsEnabled bool `yaml:"metrics_enabled"`
	PprofEnabled   bool `yaml:"pprof_enabled"`
}

type AuditConfig struct {
	Enabled    bool  `yaml:"enabled"`
	MaxSizeMB  int64 `yaml:"max_size_mb"`
	MaxBackups int   `yaml:"max_backups"`
}

// Default returns production-friendly configuration defaults.
func Default() Config {
	perfOn := true
	perfVerbose := false
	cfg := Config{
		Server: ServerConfig{
			HTTPEnabled:  true,
			TCPEnabled:   false,
			HTTPPort:     8080,
			TCPPort:      8081,
			ReadTimeout:  "30s",
			WriteTimeout: "30s",
		},
		Storage: defaultStorageConfig(),
		Query: QueryConfig{
			MaxSamples:    1000000,
			MaxConcurrent: 16,
			Timeout:       "30s",
		},
		GC: GCConfig{
			Interval:    "1h",
			GracePeriod: "24h",
		},
		Cluster: ClusterConfig{
			SnowflakeNodeID: 1,
		},
		Auth: AuthConfig{
			Enabled: true, AccessTokenTTL: "15m",
		},
		Logging: LoggingConfig{
			Level:           "info",
			Format:          "auto",
			PerfEnabled:     &perfOn,
			PerfVerbose:     &perfVerbose,
			SlowThresholdMS: 100,
			AccessLog:       AccessLogConfig{Enabled: true},
		},
		Diagnostics: DiagnosticsConfig{MetricsEnabled: true},
		Audit:       AuditConfig{Enabled: true, MaxSizeMB: 100, MaxBackups: 10},
	}
	return cfg
}

func defaultStorageConfig() StorageConfig {
	return StorageConfig{
		DataDir:                         "./data",
		MemTableSize:                    64 * 1024 * 1024,
		MemTableCount:                   2,
		MaxWindowDurationMs:             domain.DefaultWindowDurationMs,
		ImportMaxWindowDurationMs:       domain.DefaultImportWindowDurationMs,
		ImportAutoWindowDuration:        true,
		SegmentDurationSec:              domain.DefaultSegmentDurationSec,
		FlushInterval:                   "5m",
		CompactionInterval:              "1h",
		CompactionTargetFileSize:        domain.DefaultCompactionTargetFileSize,
		ImportBestPolicy:                "balanced",
		CompactL2BestPolicy:             "smallest",
		CompressionCandidateConcurrency: 3,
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
	if c.Auth.Enabled && (strings.TrimSpace(c.Server.TLSCertFile) == "" || strings.TrimSpace(c.Server.TLSKeyFile) == "") {
		return fmt.Errorf("server.tls_cert_file and server.tls_key_file are required when auth is enabled")
	}
	if ttl, err := time.ParseDuration(c.Auth.AccessTokenTTL); err != nil || ttl <= 0 || ttl > MaxAccessTokenTTL {
		return fmt.Errorf("auth.access_token_ttl must be a positive duration no greater than %s", MaxAccessTokenTTL)
	}
	if c.Storage.DataDir == "" {
		return fmt.Errorf("storage.data_dir is required")
	}
	if c.Storage.MemTableSize <= 0 {
		return fmt.Errorf("storage.memtable_size must be positive")
	}
	if c.Storage.MemTableCount < 2 {
		return fmt.Errorf("storage.memtable_count must be at least 2")
	}
	if c.Storage.CompressionCandidateConcurrency < 0 {
		return fmt.Errorf("storage.compression_candidate_concurrency must be non-negative")
	}
	for name, value := range map[string]string{"storage.import_best_policy": c.Storage.ImportBestPolicy, "storage.compact_l2_best_policy": c.Storage.CompactL2BestPolicy} {
		if value != "smallest" && value != "balanced" {
			return fmt.Errorf("%s must be smallest or balanced", name)
		}
	}
	if c.Query.MaxSamples < 0 {
		return fmt.Errorf("query.max_samples must be non-negative")
	}
	if c.Query.MaxConcurrent < 0 {
		return fmt.Errorf("query.max_concurrent must be non-negative")
	}
	if c.Storage.MaxWindowDurationMs == 0 {
		c.Storage.MaxWindowDurationMs = domain.DefaultWindowDurationMs
	}
	if c.Storage.ImportMaxWindowDurationMs == 0 {
		c.Storage.ImportMaxWindowDurationMs = domain.DefaultImportWindowDurationMs
	}
	if c.Storage.CompactionTargetFileSize == 0 {
		c.Storage.CompactionTargetFileSize = domain.DefaultCompactionTargetFileSize
	}
	if c.Storage.CompactionTargetFileSize < 0 {
		return fmt.Errorf("storage.compaction_target_file_size must be non-negative")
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
	if _, err := parseNonNegativeDuration(c.Query.Timeout, "query.timeout"); err != nil {
		return err
	}
	if c.Logging.Level != "" && !validLogLevel(c.Logging.Level) {
		return fmt.Errorf("logging.level must be debug, info, warn, or error")
	}
	if c.Logging.Format != "" && c.Logging.Format != "auto" && c.Logging.Format != "text" && c.Logging.Format != "json" {
		return fmt.Errorf("logging.format must be auto, text, or json")
	}
	if c.Audit.MaxSizeMB < 0 || c.Audit.MaxBackups < 0 {
		return fmt.Errorf("audit rotation settings must be non-negative")
	}
	if _, err := c.AllowedIPList(); err != nil {
		return err
	}
	return nil
}

// AllowedIPList parses server.allowed_ips for HTTP/TCP access control.
func (c *Config) AllowedIPList() (ipallow.List, error) {
	return ipallow.New(c.Server.AllowedIPs)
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
