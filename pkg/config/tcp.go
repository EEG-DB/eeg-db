package config

import "time"

// TCPServerSettings contains transport-ready TCP listener settings.
type TCPServerSettings struct {
	Port         int
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	TLSCertFile  string
	TLSKeyFile   string
}

// TCPServerSettings builds TCP settings from the shared YAML server section.
func (c *Config) TCPServerSettings() (TCPServerSettings, error) {
	read, err := parseNonNegativeDuration(c.Server.ReadTimeout, "server.read_timeout")
	if err != nil {
		return TCPServerSettings{}, err
	}
	write, err := parseNonNegativeDuration(c.Server.WriteTimeout, "server.write_timeout")
	if err != nil {
		return TCPServerSettings{}, err
	}
	return TCPServerSettings{
		Port: c.Server.TCPPort, ReadTimeout: read, WriteTimeout: write, TLSCertFile: c.Server.TLSCertFile, TLSKeyFile: c.Server.TLSKeyFile,
	}, nil
}
