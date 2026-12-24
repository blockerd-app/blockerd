package dns

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"net"
	"strings"
)

// MobileConfigOptions configures an Apple iOS/iPadOS/macOS DNS configuration profile (.mobileconfig).
type MobileConfigOptions struct {
	Protocol        string   // "doh" | "dot"
	Hostname        string   // DNS server hostname (e.g. "dns.home.example.com")
	DOHURL          string   // e.g. "https://dns.home.example.com/dns-query" (required for protocol=doh)
	ServerAddresses []string // Optional bootstrap IPs (IPv4/IPv6) so iOS can resolve Hostname
	ProfileName     string   // Display name in Settings -> VPN & Device Management
	Organization    string   // Optional organization label
	OnlySSIDs       []string // If non-empty, enable encrypted DNS only on these Wi-Fi SSIDs (ideal for LAN-only servers)
	ExcludeSSIDs    []string // Optional Wi-Fi SSIDs where encrypted DNS should disconnect
	CertDER         []byte   // Optional DER-encoded root/self-signed cert to embed as com.apple.security.root
}

// GenerateMobileConfig produces a standards-compliant Apple configuration profile
// (.mobileconfig XML plist) using com.apple.dnsSettings.managed (iOS 14+ / macOS 11+).
func GenerateMobileConfig(opts MobileConfigOptions) ([]byte, error) {
	proto := strings.ToLower(strings.TrimSpace(opts.Protocol))
	if proto == "" {
		proto = "doh"
	}
	if proto != "doh" && proto != "dot" {
		return nil, fmt.Errorf("protocol must be doh or dot, got %q", opts.Protocol)
	}

	host := strings.TrimSuffix(strings.TrimSpace(opts.Hostname), ".")
	if host == "" {
		return nil, errors.New("hostname is required to generate an Apple .mobileconfig profile")
	}
	dohURL := strings.TrimSpace(opts.DOHURL)
	if proto == "doh" {
		if dohURL == "" {
			dohURL = "https://" + host + "/dns-query"
		}
		if !strings.HasPrefix(dohURL, "https://") {
			return nil, errors.New("DoH ServerURL must begin with https://")
		}
	}

	name := strings.TrimSpace(opts.ProfileName)
	if name == "" {
		name = "BlockerD Encrypted DNS"
	}
	org := strings.TrimSpace(opts.Organization)
	if org == "" {
		org = "BlockerD"
	}

	var cleanIPs []string
	for _, raw := range opts.ServerAddresses {
		if ip := net.ParseIP(strings.TrimSpace(raw)); ip != nil {
			cleanIPs = append(cleanIPs, ip.String())
		}
	}
	var onlySSIDs, excludeSSIDs []string
	for _, s := range opts.OnlySSIDs {
		if s = strings.TrimSpace(s); s != "" {
			onlySSIDs = append(onlySSIDs, s)
		}
	}
	for _, s := range opts.ExcludeSSIDs {
		if s = strings.TrimSpace(s); s != "" {
			excludeSSIDs = append(excludeSSIDs, s)
		}
	}

	profileID := fmt.Sprintf("app.blockerd.dns.%s.%s", proto, sanitizeID(host))
	profileUUID := deterministicUUID("profile:" + profileID)
	dnsUUID := deterministicUUID("dns:" + profileID)
	certUUID := deterministicUUID("cert:" + profileID)

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString(`<plist version="1.0">` + "\n")
	b.WriteString(`<dict>` + "\n")
	b.WriteString("\t<key>PayloadContent</key>\n\t<array>\n")

	// Payload 1: DNS Settings (com.apple.dnsSettings.managed)
	b.WriteString("\t\t<dict>\n")
	b.WriteString("\t\t\t<key>DNSSettings</key>\n\t\t\t<dict>\n")
	if proto == "doh" {
		b.WriteString("\t\t\t\t<key>DNSProtocol</key>\n\t\t\t\t<string>HTTPS</string>\n")
		b.WriteString("\t\t\t\t<key>ServerURL</key>\n\t\t\t\t<string>" + xmlEsc(dohURL) + "</string>\n")
	} else {
		b.WriteString("\t\t\t\t<key>DNSProtocol</key>\n\t\t\t\t<string>TLS</string>\n")
		b.WriteString("\t\t\t\t<key>ServerName</key>\n\t\t\t\t<string>" + xmlEsc(host) + "</string>\n")
	}
	if len(cleanIPs) > 0 {
		b.WriteString("\t\t\t\t<key>ServerAddresses</key>\n\t\t\t\t<array>\n")
		for _, ip := range cleanIPs {
			b.WriteString("\t\t\t\t\t<string>" + xmlEsc(ip) + "</string>\n")
		}
		b.WriteString("\t\t\t\t</array>\n")
	}
	b.WriteString("\t\t\t</dict>\n")

	// OnDemandRules (controls whether profile applies everywhere or only on specific Wi-Fi SSIDs)
	b.WriteString("\t\t\t<key>OnDemandRules</key>\n\t\t\t<array>\n")
	if len(onlySSIDs) > 0 {
		b.WriteString("\t\t\t\t<dict>\n")
		b.WriteString("\t\t\t\t\t<key>Action</key>\n\t\t\t\t\t<string>Connect</string>\n")
		b.WriteString("\t\t\t\t\t<key>InterfaceTypeMatch</key>\n\t\t\t\t\t<string>WiFi</string>\n")
		b.WriteString("\t\t\t\t\t<key>SSIDMatch</key>\n\t\t\t\t\t<array>\n")
		for _, ssid := range onlySSIDs {
			b.WriteString("\t\t\t\t\t\t<string>" + xmlEsc(ssid) + "</string>\n")
		}
		b.WriteString("\t\t\t\t\t</array>\n")
		b.WriteString("\t\t\t\t</dict>\n")
		b.WriteString("\t\t\t\t<dict>\n")
		b.WriteString("\t\t\t\t\t<key>Action</key>\n\t\t\t\t\t<string>Disconnect</string>\n")
		b.WriteString("\t\t\t\t</dict>\n")
	} else {
		if len(excludeSSIDs) > 0 {
			b.WriteString("\t\t\t\t<dict>\n")
			b.WriteString("\t\t\t\t\t<key>Action</key>\n\t\t\t\t\t<string>Disconnect</string>\n")
			b.WriteString("\t\t\t\t\t<key>InterfaceTypeMatch</key>\n\t\t\t\t\t<string>WiFi</string>\n")
			b.WriteString("\t\t\t\t\t<key>SSIDMatch</key>\n\t\t\t\t\t<array>\n")
			for _, ssid := range excludeSSIDs {
				b.WriteString("\t\t\t\t\t\t<string>" + xmlEsc(ssid) + "</string>\n")
			}
			b.WriteString("\t\t\t\t\t</array>\n")
			b.WriteString("\t\t\t\t</dict>\n")
		}
		b.WriteString("\t\t\t\t<dict>\n")
		b.WriteString("\t\t\t\t\t<key>Action</key>\n\t\t\t\t\t<string>Connect</string>\n")
		b.WriteString("\t\t\t\t</dict>\n")
	}
	b.WriteString("\t\t\t</array>\n")

	b.WriteString("\t\t\t<key>PayloadDescription</key>\n\t\t\t<string>Configures encrypted DNS (" + strings.ToUpper(proto) + ") via BlockerD</string>\n")
	b.WriteString("\t\t\t<key>PayloadDisplayName</key>\n\t\t\t<string>" + xmlEsc(name) + "</string>\n")
	b.WriteString("\t\t\t<key>PayloadIdentifier</key>\n\t\t\t<string>" + xmlEsc(profileID+".dns") + "</string>\n")
	b.WriteString("\t\t\t<key>PayloadType</key>\n\t\t\t<string>com.apple.dnsSettings.managed</string>\n")
	b.WriteString("\t\t\t<key>PayloadUUID</key>\n\t\t\t<string>" + dnsUUID + "</string>\n")
	b.WriteString("\t\t\t<key>PayloadVersion</key>\n\t\t\t<integer>1</integer>\n")
	b.WriteString("\t\t</dict>\n")

	// Optional Payload 2: Embedded CA/self-signed certificate for LAN testing
	if len(opts.CertDER) > 0 {
		b64 := base64.StdEncoding.EncodeToString(opts.CertDER)
		b.WriteString("\t\t<dict>\n")
		b.WriteString("\t\t\t<key>PayloadCertificateFileName</key>\n\t\t\t<string>blockerd-dns.cer</string>\n")
		b.WriteString("\t\t\t<key>PayloadContent</key>\n\t\t\t<data>\n")
		for i := 0; i < len(b64); i += 64 {
			end := i + 64
			if end > len(b64) {
				end = len(b64)
			}
			b.WriteString("\t\t\t" + b64[i:end] + "\n")
		}
		b.WriteString("\t\t\t</data>\n")
		b.WriteString("\t\t\t<key>PayloadDescription</key>\n\t\t\t<string>Trusts BlockerD local TLS certificate for encrypted DNS</string>\n")
		b.WriteString("\t\t\t<key>PayloadDisplayName</key>\n\t\t\t<string>" + xmlEsc(name) + " Certificate</string>\n")
		b.WriteString("\t\t\t<key>PayloadIdentifier</key>\n\t\t\t<string>" + xmlEsc(profileID+".cert") + "</string>\n")
		b.WriteString("\t\t\t<key>PayloadType</key>\n\t\t\t<string>com.apple.security.root</string>\n")
		b.WriteString("\t\t\t<key>PayloadUUID</key>\n\t\t\t<string>" + certUUID + "</string>\n")
		b.WriteString("\t\t\t<key>PayloadVersion</key>\n\t\t\t<integer>1</integer>\n")
		b.WriteString("\t\t</dict>\n")
	}

	b.WriteString("\t</array>\n")
	b.WriteString("\t<key>PayloadDescription</key>\n\t<string>Routes DNS queries over encrypted " + strings.ToUpper(proto) + " to " + xmlEsc(host) + "</string>\n")
	b.WriteString("\t<key>PayloadDisplayName</key>\n\t<string>" + xmlEsc(name) + "</string>\n")
	b.WriteString("\t<key>PayloadIdentifier</key>\n\t<string>" + xmlEsc(profileID) + "</string>\n")
	b.WriteString("\t<key>PayloadOrganization</key>\n\t<string>" + xmlEsc(org) + "</string>\n")
	b.WriteString("\t<key>PayloadRemovalDisallowed</key>\n\t<false/>\n")
	b.WriteString("\t<key>PayloadType</key>\n\t<string>Configuration</string>\n")
	b.WriteString("\t<key>PayloadUUID</key>\n\t<string>" + profileUUID + "</string>\n")
	b.WriteString("\t<key>PayloadVersion</key>\n\t<integer>1</integer>\n")
	b.WriteString(`</dict>` + "\n")
	b.WriteString(`</plist>` + "\n")

	return []byte(b.String()), nil
}

func xmlEsc(s string) string {
	return html.EscapeString(s)
}

func sanitizeID(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), ".-")
	if out == "" {
		return "local"
	}
	return out
}

func deterministicUUID(seed string) string {
	h := sha256.Sum256([]byte(seed))
	h[6] = (h[6] & 0x0f) | 0x40
	h[8] = (h[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08X-%04X-%04X-%04X-%012X",
		h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}
