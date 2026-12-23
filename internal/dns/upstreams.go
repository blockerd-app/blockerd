package dns

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// NormalizeUpstream validates and normalizes a single upstream DNS server entry.
// Accepted formats:
//   - Plain IPv4/IPv6 address (port defaults to 53), e.g. "1.1.1.1" -> "1.1.1.1:53"
//   - Plain IP:port, e.g. "9.9.9.9:53" or "[2606:4700:4700::1111]:53"
//   - DNS-over-HTTPS URL, e.g. "https://cloudflare-dns.com/dns-query"
func NormalizeUpstream(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("upstream address cannot be empty")
	}
	if strings.ContainsAny(s, " \t\r\n") {
		return "", fmt.Errorf("invalid upstream %q: must not contain whitespace", s)
	}
	if IsDoHUpstream(s) {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return "", fmt.Errorf("invalid DoH upstream %q", s)
		}
		return u.String(), nil
	}
	if strings.Contains(s, "://") {
		return "", fmt.Errorf("invalid upstream %q: unsupported scheme (use https:// for DoH or IP:port)", s)
	}

	// Bare IP (IPv4 or IPv6, optionally bracketed) -> default port 53
	if ip := net.ParseIP(strings.Trim(s, "[]")); ip != nil {
		return net.JoinHostPort(ip.String(), "53"), nil
	}

	// Host:port -> require valid IP and valid numeric port
	host, portStr, err := net.SplitHostPort(s)
	if err != nil {
		return "", fmt.Errorf("invalid upstream %q: expected IP, IP:port, or https:// DoH URL", s)
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return "", fmt.Errorf("invalid upstream %q: host must be an IP address (or use an https:// DoH URL)", s)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return "", fmt.Errorf("invalid upstream %q: port must be between 1 and 65535", s)
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(port)), nil
}

// NormalizeUpstreams validates, normalizes, and checks for duplicates across an ordered list of upstreams.
func NormalizeUpstreams(raw []string) ([]string, error) {
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, entry := range raw {
		norm, err := NormalizeUpstream(entry)
		if err != nil {
			return nil, err
		}
		if seen[norm] {
			return nil, fmt.Errorf("duplicate upstream %q", norm)
		}
		seen[norm] = true
		out = append(out, norm)
	}
	return out, nil
}

// NormalizeRemoteDNS validates and normalizes a remote Blocker DNS target ("ip:port",
// bare IP, "hostname:port" resolved to an IP, or DoH URL). Loopback targets are
// rejected to prevent local blockerd from forwarding to itself in a loop.
func NormalizeRemoteDNS(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if strings.ContainsAny(s, " \t\r\n") {
		return "", fmt.Errorf("invalid remote_dns %q: must not contain whitespace", s)
	}
	if IsDoHUpstream(s) {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return "", fmt.Errorf("invalid remote_dns DoH URL %q", s)
		}
		h := strings.ToLower(strings.Trim(u.Hostname(), "[]"))
		if h == "localhost" {
			return "", fmt.Errorf("invalid remote_dns %q: loopback address is not allowed", s)
		}
		if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() {
			return "", fmt.Errorf("invalid remote_dns %q: loopback address is not allowed", s)
		}
		return u.String(), nil
	}
	if norm, err := NormalizeUpstream(s); err == nil {
		host, _, _ := net.SplitHostPort(norm)
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return "", fmt.Errorf("invalid remote_dns %q: loopback address is not allowed", s)
		}
		return norm, nil
	}

	// Allow hostname or hostname:port (e.g. raspi-400.local:53) by resolving it to a non-loopback IP.
	host, portStr := s, "53"
	if strings.Contains(s, ":") {
		var err error
		host, portStr, err = net.SplitHostPort(s)
		if err != nil {
			return "", fmt.Errorf("invalid remote_dns %q: expected IP:port or host:port", s)
		}
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return "", fmt.Errorf("invalid remote_dns %q: port must be between 1 and 65535", s)
	}
	if strings.EqualFold(host, "localhost") {
		return "", fmt.Errorf("invalid remote_dns %q: loopback address is not allowed", s)
	}
	ips, err := net.LookupIP(host)
	if err != nil || len(ips) == 0 {
		return "", fmt.Errorf("invalid remote_dns %q: could not resolve host %q", s, host)
	}
	var chosen net.IP
	for _, ip := range ips {
		if ip.IsLoopback() {
			continue
		}
		if v4 := ip.To4(); v4 != nil {
			chosen = v4
			break
		}
		if chosen == nil {
			chosen = ip
		}
	}
	if chosen == nil {
		return "", fmt.Errorf("invalid remote_dns %q: host resolved only to loopback", s)
	}
	return net.JoinHostPort(chosen.String(), strconv.Itoa(port)), nil
}
