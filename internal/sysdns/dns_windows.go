//go:build windows

package sysdns

import (
	"bufio"
	"net"
	"net/netip"
	"os/exec"
	"strings"
)

// GetDomainResolvers returns per-domain DNS servers ("host:port") from Windows
// NRPT rules (used by WireGuard and VPN split-DNS on Windows).
func GetDomainResolvers() map[string][]string {
	o, err := out("powershell", "-NoProfile", "-Command",
		`Get-DnsClientNrptRule | Where-Object {$_.NameServers -ne $null -and $_.Namespace -ne $null} | ForEach-Object { ($_.Namespace -join ',') + '=' + ($_.NameServers -join ',') }`)
	if err != nil {
		return nil
	}
	return parseWindowsNRPT(o)
}

func parseWindowsNRPT(raw string) map[string][]string {
	domains := map[string][]string{}
	for _, line := range strings.Split(raw, "\n") {
		nsPart, srvPart, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		var servers []string
		for _, s := range strings.Split(srvPart, ",") {
			s = strings.TrimSpace(s)
			addr, err := netip.ParseAddr(s)
			if err != nil || addr.IsLoopback() {
				continue
			}
			servers = append(servers, net.JoinHostPort(addr.String(), "53"))
		}
		if len(servers) == 0 {
			continue
		}
		for _, ns := range strings.Split(nsPart, ",") {
			dom := strings.ToLower(strings.Trim(strings.TrimSpace(ns), "."))
			if dom == "" {
				continue
			}
			for _, s := range servers {
				exists := false
				for _, cur := range domains[dom] {
					if cur == s {
						exists = true
						break
					}
				}
				if !exists {
					domains[dom] = append(domains[dom], s)
				}
			}
		}
	}
	if len(domains) == 0 {
		return nil
	}
	return domains
}

func GetSystemUpstreamDNS() []string {
	cmd := exec.Command("powershell", "-NoProfile", "-Command",
		"Get-DnsClientServerAddress -AddressFamily IPv4 | Where-Object {$_.ServerAddresses -ne $null} | Select-Object -ExpandProperty ServerAddresses")
	output, err := cmd.Output()
	if err != nil {
		return nil
	}

	var servers []string
	scanner := bufio.NewScanner(strings.NewReader(string(output)))
	for scanner.Scan() {
		ip := strings.TrimSpace(scanner.Text())
		if ip != "" && ip != "127.0.0.1" && !strings.HasPrefix(ip, "127.") {
			exists := false
			for _, s := range servers {
				if s == ip {
					exists = true
					break
				}
			}
			if !exists {
				servers = append(servers, ip)
			}
		}
	}
	return servers
}
