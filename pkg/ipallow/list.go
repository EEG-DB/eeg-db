package ipallow

import (
	"fmt"
	"net"
	"strings"
)

// List is an IP/CIDR allowlist. Empty means allow all hosts.
type List struct {
	nets  []*net.IPNet
	addrs []net.IP
}

// New parses CIDRs (10.0.0.0/8) or host IPs (127.0.0.1, ::1).
func New(entries []string) (List, error) {
	var l List
	for _, raw := range entries {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if strings.Contains(s, "/") {
			_, n, err := net.ParseCIDR(s)
			if err != nil {
				return List{}, fmt.Errorf("invalid CIDR %q: %w", s, err)
			}
			l.nets = append(l.nets, n)
			continue
		}
		ip := net.ParseIP(s)
		if ip == nil {
			return List{}, fmt.Errorf("invalid IP %q", s)
		}
		l.addrs = append(l.addrs, normalizeIP(ip))
	}
	return l, nil
}

// Enabled reports whether any allowlist entries are configured.
func (l List) Enabled() bool {
	return len(l.nets) > 0 || len(l.addrs) > 0
}

// Allowed reports whether ip is permitted. Empty list allows all.
func (l List) Allowed(ip net.IP) bool {
	if !l.Enabled() {
		return true
	}
	ip = normalizeIP(ip)
	if ip == nil {
		return false
	}
	for _, a := range l.addrs {
		if a.Equal(ip) {
			return true
		}
	}
	for _, n := range l.nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// HostAllowed checks a host:port or host address from net.Conn.RemoteAddr / http.Request.RemoteAddr.
func (l List) HostAllowed(hostPort string) bool {
	if !l.Enabled() {
		return true
	}
	host, _, err := net.SplitHostPort(hostPort)
	if err != nil {
		host = hostPort
	}
	host = strings.Trim(host, "[]")
	return l.Allowed(net.ParseIP(host))
}

func normalizeIP(ip net.IP) net.IP {
	if ip == nil {
		return nil
	}
	if v4 := ip.To4(); v4 != nil {
		return v4
	}
	return ip
}
