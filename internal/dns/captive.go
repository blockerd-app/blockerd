package dns

import "strings"

// captiveExact holds OS captive-portal connectivity check domains and common
// enterprise/hotel captive-portal login hostnames. These must never be blocked
// or cached, and must query the current network's DHCP/system DNS first so the
// Wi-Fi gateway can trigger the captive-portal sign-in sheet.
var captiveExact = map[string]bool{
	// Apple macOS / iOS CaptiveNetworkAssistant (CNA)
	"captive.apple.com":       true,
	"airport.us":              true,
	"www.airport.us":          true,
	"ibook.info":              true,
	"www.ibook.info":          true,
	"itools.info":             true,
	"www.itools.info":         true,
	"thinkdifferent.us":       true,
	"www.thinkdifferent.us":   true,
	"appleiphonecell.com":     true,
	"www.appleiphonecell.com": true,

	// Google / Android / Chrome
	"connectivitycheck.gstatic.com": true,
	"connectivitycheck.android.com": true,
	"clients3.google.com":           true,
	"clients1.google.com":           true,

	// Microsoft / Windows NCSI
	"msftconnecttest.com":      true,
	"www.msftconnecttest.com":  true,
	"ipv6.msftconnecttest.com": true,
	"msftncsi.com":             true,
	"www.msftncsi.com":         true,

	// Firefox / Linux / manual HTTP portal triggers
	"detectportal.firefox.com": true,
	"nmcheck.gnome.org":        true,
	"networkcheck.kde.org":     true,
	"neverssl.com":             true,
	"www.neverssl.com":         true,

	// Common Wi-Fi controller local portal hostnames (resolved only by local AP/DHCP DNS)
	"securelogin.arubanetworks.com": true,
	"instant.arubanetworks.com":     true,
	"captive.portal":                true,
}

// IsCaptivePortalDomain reports whether name is a known OS captive-portal
// probe or local Wi-Fi login portal domain.
func IsCaptivePortalDomain(name string) bool {
	d := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
	if d == "" {
		return false
	}
	if captiveExact[d] {
		return true
	}
	return strings.HasSuffix(d, ".captive.apple.com") ||
		strings.HasSuffix(d, ".msftconnecttest.com") ||
		strings.HasSuffix(d, ".captive.portal")
}
