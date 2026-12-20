package config

import (
	"fmt"
	"net/netip"
	"strings"

	"github.com/EEG-DB/eeg-db/pkg/ipallow"
)

// ValidateTLS keeps the plaintext proxy listener an explicit opt-in.
func (s *ServerConfig) ValidateTLS() error {
	s.TLSCertFile = strings.TrimSpace(s.TLSCertFile)
	s.TLSKeyFile = strings.TrimSpace(s.TLSKeyFile)
	if (s.TLSCertFile == "") != (s.TLSKeyFile == "") {
		return fmt.Errorf("server.tls_cert_file and server.tls_key_file must be set together")
	}
	if s.BindAddress != "" {
		if _, err := netip.ParseAddr(s.BindAddress); err != nil {
			return fmt.Errorf("server.bind_address must be an IP address")
		}
	}
	switch s.TLSMode {
	case "", "auto":
		if len(s.TrustedProxies) > 0 {
			return fmt.Errorf("server.trusted_proxies requires server.tls_mode=proxy")
		}
	case "proxy":
		if s.TLSCertFile != "" {
			return fmt.Errorf("server.tls_mode=proxy cannot be combined with server TLS certificates")
		}
		if s.BindAddress == "" {
			s.BindAddress = "127.0.0.1"
		}
		if !privateAddress(s.BindAddress) {
			return fmt.Errorf("proxy mode requires a loopback or private server.bind_address")
		}
		if len(s.TrustedProxies) == 0 {
			return fmt.Errorf("proxy mode requires server.trusted_proxies")
		}
		for _, host := range s.TrustedProxies {
			if !privateAddress(host) {
				return fmt.Errorf("server.trusted_proxies must contain individual loopback or private IP addresses")
			}
		}
	default:
		return fmt.Errorf("server.tls_mode must be auto or proxy")
	}
	return nil
}

func privateAddress(host string) bool {
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.Zone() == "" && (addr.IsLoopback() || addr.IsPrivate())
}

func (s ServerConfig) ProxyList() (ipallow.List, error) {
	return ipallow.New(s.TrustedProxies)
}
