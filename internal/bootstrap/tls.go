package bootstrap

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/EEG-DB/eeg-db/pkg/config"
	"github.com/EEG-DB/eeg-db/pkg/logging"
)

// PrepareTLS runs only for serve. Offline tools should never create keys.
func PrepareTLS(cfg *config.Config) error {
	s := &cfg.Server
	if err := s.ValidateTLS(); err != nil {
		return err
	}
	if s.TLSMode == "proxy" {
		return nil
	}
	if s.TLSCertFile != "" {
		_, err := tls.LoadX509KeyPair(s.TLSCertFile, s.TLSKeyFile)
		return err
	}
	dir := filepath.Join(cfg.Storage.DataDir, "tls")
	if err := ensureServerIdentity(dir); err != nil {
		return fmt.Errorf("automatic TLS in %s: %w", dir, err)
	}
	s.TLSCertFile = filepath.Join(dir, "server.crt")
	s.TLSKeyFile = filepath.Join(dir, "server.key")
	ca, err := readAuthority(dir)
	if err != nil {
		return err
	}
	pair, err := tls.LoadX509KeyPair(s.TLSCertFile, s.TLSKeyFile)
	if err != nil {
		return err
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return err
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: "localhost"}); err != nil {
		return fmt.Errorf("verify automatic TLS identity in %s: %w", dir, err)
	}
	log := logging.L("tls")
	log.Info("using automatic TLS", "ca_file", filepath.Join(dir, "ca.crt"), "expires_at", leaf.NotAfter)
	if err := publishLocalCA(*s, ca); err != nil {
		log.Warn("local CA discovery unavailable; specify the CA file on the client", "err", err)
	}
	return nil
}

func readAuthority(dir string) (*x509.Certificate, error) {
	path := filepath.Join(dir, "ca.crt")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" || len(rest) != 0 {
		return nil, fmt.Errorf("invalid CA file %s", path)
	}
	ca, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, err
	}
	if err := ca.CheckSignatureFrom(ca); err != nil {
		return nil, fmt.Errorf("invalid local CA: %w", err)
	}
	return ca, nil
}

func ensureServerIdentity(dir string) error {
	info, err := os.Lstat(dir)
	if err == nil {
		if !info.IsDir() {
			return fmt.Errorf("expected a directory, not a link or file")
		}
		for _, name := range []string{"ca.crt", "server.crt", "server.key"} {
			f, err := os.Lstat(filepath.Join(dir, name))
			if err != nil {
				return fmt.Errorf("incomplete identity, restore the original files: %w", err)
			}
			if !f.Mode().IsRegular() {
				return fmt.Errorf("%s must be a regular file", name)
			}
			if runtime.GOOS != "windows" && name == "server.key" && f.Mode().Perm()&0077 != 0 {
				return fmt.Errorf("server.key must be private (mode 0600)")
			}
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return err
	}
	// Publish the complete identity in one rename, never replace individual
	// files on a partial or corrupt installation.
	staging, err := os.MkdirTemp(filepath.Dir(dir), ".tls-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	if err := generateIdentity(staging); err != nil {
		return err
	}
	return os.Rename(staging, dir)
}

func generateIdentity(dir string) error {
	// Keep the signing key in memory only. This CA issues one server certificate.
	issuer, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	ca := &x509.Certificate{
		Subject:   pkix.Name{CommonName: "EEGDB local CA"},
		NotBefore: now.Add(-5 * time.Minute), NotAfter: now.AddDate(5, 0, 0),
		BasicConstraintsValid: true, IsCA: true, MaxPathLenZero: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, ca, ca, &issuer.PublicKey, issuer)
	if err != nil {
		return err
	}
	ca, err = x509.ParseCertificate(der)
	if err != nil {
		return err
	}
	leaf := &x509.Certificate{
		Subject:   pkix.Name{CommonName: "EEGDB server"},
		NotBefore: ca.NotBefore, NotAfter: ca.NotAfter,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
	}
	// Some systems use a Unicode device name. DNS SAN entries are IA5 strings.
	if name, err := os.Hostname(); err == nil && name != "" && name != "localhost" &&
		strings.IndexFunc(name, func(r rune) bool { return r <= ' ' || r >= 127 || r == '*' }) < 0 {
		leaf.DNSNames = append(leaf.DNSNames, name)
	}
	addrs, err := net.InterfaceAddrs()
	if err == nil {
		for _, addr := range addrs {
			if network, ok := addr.(*net.IPNet); ok && network.IP.IsGlobalUnicast() {
				leaf.IPAddresses = append(leaf.IPAddresses, network.IP)
			}
		}
	}
	certDER, err := x509.CreateCertificate(rand.Reader, leaf, ca, &key.PublicKey, issuer)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	for name, block := range map[string]*pem.Block{
		"ca.crt":     {Type: "CERTIFICATE", Bytes: ca.Raw},
		"server.crt": {Type: "CERTIFICATE", Bytes: certDER},
		"server.key": {Type: "PRIVATE KEY", Bytes: keyDER},
	} {
		if err := os.WriteFile(filepath.Join(dir, name), pem.EncodeToMemory(block), 0600); err != nil {
			return err
		}
	}
	return nil
}

// Only publish the public CA for local EEGDB clients, scoped to this user
// and port. Do not modify the system trust store or rely on the client cwd.
func publishLocalCA(s config.ServerConfig, ca *x509.Certificate) error {
	if s.BindAddress != "" {
		ip := net.ParseIP(s.BindAddress)
		if !ip.IsLoopback() && !ip.IsUnspecified() {
			return nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".eegdb", "tls")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	for _, listener := range []struct {
		enabled bool
		port    int
	}{{s.HTTPEnabled, s.HTTPPort}, {s.TCPEnabled, s.TCPPort}} {
		if !listener.enabled {
			continue
		}
		target := filepath.Join(dir, fmt.Sprintf("localhost-%d.crt", listener.port))
		f, err := os.CreateTemp(dir, ".ca-*")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		err = pem.Encode(f, &pem.Block{Type: "CERTIFICATE", Bytes: ca.Raw})
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if err := os.Rename(f.Name(), target); err != nil {
			return err
		}
	}
	return nil
}
