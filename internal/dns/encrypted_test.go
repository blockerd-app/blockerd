package dns

import (
	"crypto/tls"
	"encoding/xml"
	"strings"
	"testing"
	"time"

	mdns "github.com/miekg/dns"
)

func TestDoTServerEndToEndAndLiveReload(t *testing.T) {
	h := &Handler{Matcher: &mockMatcher{blocked: map[string]bool{"ads.dot.test": true}}, Cache: NewCache(64)}

	mgr := &EncryptedManager{
		Handler: h,
		DataDir: t.TempDir(),
	}
	defer mgr.Shutdown()

	// Start DoT on an ephemeral port using auto-generated self-signed ECDSA cert
	cfg := EncryptedConfig{
		Hostname:   "dns.home.test",
		DOTEnabled: true,
		DOTAddr:    "127.0.0.1:0",
		CertMode:   CertModeSelfSigned,
	}
	if err := mgr.Apply(cfg); err != nil {
		t.Fatalf("EncryptedManager.Apply error: %v", err)
	}

	st := mgr.Status()
	if !st.DOTRunning || st.DOTBound == "" {
		t.Fatalf("expected DoT running, got %+v", st)
	}
	if !st.Cert.Valid || !st.Cert.SelfSigned || st.Cert.DaysLeft < 3600 {
		t.Fatalf("expected valid 10-year self-signed cert, got %+v", st.Cert)
	}

	// Send a real RFC 7858 DNS-over-TLS query for a blocked domain
	c := &mdns.Client{
		Net:     "tcp-tls",
		Timeout: 3 * time.Second,
		TLSConfig: &tls.Config{
			InsecureSkipVerify: true,
			NextProtos:         []string{"dot"},
		},
	}
	q := new(mdns.Msg)
	q.SetQuestion("ads.dot.test.", mdns.TypeA)
	resp, _, err := c.Exchange(q, st.DOTBound)
	if err != nil {
		t.Fatalf("DoT query failed: %v", err)
	}
	if len(resp.Answer) != 1 {
		t.Fatalf("expected sinkhole answer, got %+v", resp.Answer)
	}
	if a, ok := resp.Answer[0].(*mdns.A); !ok || a.A.String() != "0.0.0.0" {
		t.Fatalf("expected 0.0.0.0 sinkhole, got %v", resp.Answer[0])
	}

	// Live-disable DoT -> status updates cleanly without restart
	cfg.DOTEnabled = false
	if err := mgr.Apply(cfg); err != nil {
		t.Fatalf("disable DoT error: %v", err)
	}
	if mgr.Status().DOTRunning {
		t.Fatalf("expected DoT stopped after disable")
	}
}

func TestGenerateMobileConfig(t *testing.T) {
	t.Run("doh_with_ssid_and_cert", func(t *testing.T) {
		xmlBytes, err := GenerateMobileConfig(MobileConfigOptions{
			Protocol:        "doh",
			Hostname:        "dns.home.example.com",
			DOHURL:          "https://dns.home.example.com/dns-query",
			ServerAddresses: []string{"10.0.2.140"},
			ProfileName:     "BlockerD Home",
			OnlySSIDs:       []string{"HomeWiFi-5G"},
			CertDER:         []byte{0x30, 0x82, 0x01, 0x02},
		})
		if err != nil {
			t.Fatalf("GenerateMobileConfig error: %v", err)
		}
		var doc any
		if err := xml.Unmarshal(xmlBytes, &doc); err != nil {
			t.Fatalf("invalid XML output: %v\n%s", err, string(xmlBytes))
		}
		s := string(xmlBytes)
		for _, want := range []string{
			"<string>HTTPS</string>",
			"<string>https://dns.home.example.com/dns-query</string>",
			"<string>10.0.2.140</string>",
			"<string>HomeWiFi-5G</string>",
			"<string>com.apple.dnsSettings.managed</string>",
			"<string>com.apple.security.root</string>",
		} {
			if !strings.Contains(s, want) {
				t.Errorf("missing %q in mobileconfig XML", want)
			}
		}
	})

	t.Run("dot_everywhere", func(t *testing.T) {
		xmlBytes, err := GenerateMobileConfig(MobileConfigOptions{
			Protocol: "dot",
			Hostname: "dns.example.com",
		})
		if err != nil {
			t.Fatalf("GenerateMobileConfig dot error: %v", err)
		}
		s := string(xmlBytes)
		if !strings.Contains(s, "<string>TLS</string>") || !strings.Contains(s, "<string>dns.example.com</string>") {
			t.Errorf("unexpected DoT mobileconfig:\n%s", s)
		}
		if strings.Contains(s, "com.apple.security.root") {
			t.Errorf("did not expect embedded cert payload when CertDER is empty")
		}
	})
}
