package config

import "time"

// HTTPServerSettings contains the transport-ready values derived from the YAML
// server, query, logging, and diagnostics sections.
type HTTPServerSettings struct {
	Port                  int
	ReadTimeout           time.Duration
	WriteTimeout          time.Duration
	MaxQuerySamples       int
	MaxReadSamples        int
	MaxQueryConcurrent    int
	QueryTimeout          time.Duration
	AccessLogEnabled      bool
	AccessLogIncludeQuery bool
	MetricsEnabled        bool
	PprofEnabled          bool
	TLSCertFile           string
	TLSKeyFile            string
}

// HTTPServerSettings builds HTTP server settings from the YAML configuration.
func (c *Config) HTTPServerSettings() (HTTPServerSettings, error) {
	read, err := parseNonNegativeDuration(c.Server.ReadTimeout, "server.read_timeout")
	if err != nil {
		return HTTPServerSettings{}, err
	}
	write, err := parseNonNegativeDuration(c.Server.WriteTimeout, "server.write_timeout")
	if err != nil {
		return HTTPServerSettings{}, err
	}
	queryTimeout, err := parseNonNegativeDuration(c.Query.Timeout, "query.timeout")
	if err != nil {
		return HTTPServerSettings{}, err
	}
	return HTTPServerSettings{
		Port:                  c.Server.HTTPPort,
		ReadTimeout:           read,
		WriteTimeout:          write,
		MaxQuerySamples:       c.Query.MaxSamples,
		MaxReadSamples:        c.Query.MaxReadSamples,
		MaxQueryConcurrent:    c.Query.MaxConcurrent,
		QueryTimeout:          queryTimeout,
		AccessLogEnabled:      c.Logging.AccessLog.Enabled,
		AccessLogIncludeQuery: c.Logging.AccessLog.IncludeQuery,
		MetricsEnabled:        c.Diagnostics.MetricsEnabled,
		PprofEnabled:          c.Diagnostics.PprofEnabled,
		TLSCertFile:           c.Server.TLSCertFile,
		TLSKeyFile:            c.Server.TLSKeyFile,
	}, nil
}
