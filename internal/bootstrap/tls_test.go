package bootstrap

import (
	"crypto/tls"
	"crypto/x509"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/EEG-DB/eeg-db/pkg/config"
	"github.com/stretchr/testify/require"
)

func localTLSConfig(t *testing.T) (config.Config, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg := config.Default()
	cfg.Storage.DataDir = filepath.Join(t.TempDir(), "database")
	cfg.Server.HTTPEnabled = true
	return cfg, home
}

func TestAutoTLSIdentityAndDiscovery(t *testing.T) {
	cfg, home := localTLSConfig(t)
	initial := cfg
	require.NoError(t, PrepareTLS(&cfg))
	dir := filepath.Join(cfg.Storage.DataDir, "tls")
	ca, err := readAuthority(dir)
	require.NoError(t, err)
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	pair, err := tls.LoadX509KeyPair(cfg.Server.TLSCertFile, cfg.Server.TLSKeyFile)
	require.NoError(t, err)
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	require.NoError(t, err)
	for _, name := range []string{"localhost", "127.0.0.1", "::1"} {
		_, err = leaf.Verify(x509.VerifyOptions{DNSName: name, Roots: roots})
		require.NoError(t, err)
	}
	require.Error(t, leaf.VerifyHostname("not-eegdb.invalid"))
	caPEM, err := os.ReadFile(filepath.Join(dir, "ca.crt"))
	require.NoError(t, err)
	for _, file := range []string{"localhost-8080.crt", "localhost-8081.crt"} {
		copy, err := os.ReadFile(filepath.Join(home, ".eegdb", "tls", file))
		require.NoError(t, err)
		require.Equal(t, caPEM, copy)
	}
	require.NoFileExists(t, filepath.Join(dir, "ca.key"))
	if runtime.GOOS != "windows" {
		key, err := os.Stat(cfg.Server.TLSKeyFile)
		require.NoError(t, err)
		require.Zero(t, key.Mode().Perm()&0077)
	}
	require.NoError(t, PrepareTLS(&initial))
	reopened, err := tls.LoadX509KeyPair(initial.Server.TLSCertFile, initial.Server.TLSKeyFile)
	require.NoError(t, err)
	require.Equal(t, pair.Certificate, reopened.Certificate)

	custom := config.Default()
	custom.Storage.DataDir = t.TempDir()
	custom.Server.TLSCertFile, custom.Server.TLSKeyFile = cfg.Server.TLSCertFile, cfg.Server.TLSKeyFile
	require.NoError(t, PrepareTLS(&custom))
	require.NoDirExists(t, filepath.Join(custom.Storage.DataDir, "tls"))
	custom.Server.TLSKeyFile = filepath.Join(dir, "missing.key")
	require.Error(t, PrepareTLS(&custom))
}

func TestIncompleteTLSNeverSilentlyChangesIdentity(t *testing.T) {
	cfg, _ := localTLSConfig(t)
	next := cfg
	require.NoError(t, PrepareTLS(&cfg))
	require.NoError(t, os.Remove(cfg.Server.TLSKeyFile))
	require.ErrorContains(t, PrepareTLS(&next), "incomplete identity")
	require.NoFileExists(t, cfg.Server.TLSKeyFile)
}

func TestProxyModeDoesNotGenerateTLS(t *testing.T) {
	cfg, home := localTLSConfig(t)
	cfg.Server.TLSMode = "proxy"
	cfg.Server.TrustedProxies = []string{"127.0.0.1"}
	require.NoError(t, PrepareTLS(&cfg))
	require.Equal(t, "127.0.0.1", cfg.Server.BindAddress)
	require.Empty(t, cfg.Server.TLSCertFile)
	require.NoDirExists(t, filepath.Join(cfg.Storage.DataDir, "tls"))
	require.NoDirExists(t, filepath.Join(home, ".eegdb"))
}
