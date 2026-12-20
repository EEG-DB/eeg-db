package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateTLS(t *testing.T) {
	for name, server := range map[string]ServerConfig{
		"cert only":          {TLSCertFile: "server.crt"},
		"key only":           {TLSKeyFile: "server.key"},
		"unknown mode":       {TLSMode: "off"},
		"missing proxies":    {TLSMode: "proxy"},
		"unrestricted proxy": {TLSMode: "proxy", TrustedProxies: []string{"0.0.0.0/0"}},
		"wildcard bind":      {TLSMode: "proxy", BindAddress: "0.0.0.0", TrustedProxies: []string{"127.0.0.1"}},
		"implicit proxy":     {TrustedProxies: []string{"127.0.0.1"}},
		"ambiguous":          {TLSMode: "proxy", TLSCertFile: "server.crt", TLSKeyFile: "server.key", TrustedProxies: []string{"127.0.0.1"}},
	} {
		t.Run(name, func(t *testing.T) { require.Error(t, server.ValidateTLS()) })
	}
	cfg := Default()
	require.NoError(t, cfg.validate())
	cfg.Server.TLSMode = "proxy"
	cfg.Server.BindAddress = "10.0.0.2"
	cfg.Server.TrustedProxies = []string{"10.0.0.1"}
	require.NoError(t, cfg.validate())
}
