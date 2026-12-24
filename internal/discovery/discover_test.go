package discovery

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/blockerd-app/blockerd/internal/store"
)

func TestNormalizeMACAndLookupVendor(t *testing.T) {
	cases := []struct {
		raw        string
		wantMAC    string
		wantVendor string
		wantKind   string
		wantRand   bool
	}{
		{"a4:83:e7:1:2:3", "a4:83:e7:01:02:03", "Apple", KindApple, false},
		{"DC-A6-32-AA-BB-CC", "dc:a6:32:aa:bb:cc", "Raspberry Pi", KindServer, false},
		{"34:3e:a4:11:22:33", "34:3e:a4:11:22:33", "Ring", KindCamera, false},
		{"00:11:32:aa:bb:cc", "00:11:32:aa:bb:cc", "Synology", KindServer, false},
		{"00:17:88:12:34:56", "00:17:88:12:34:56", "Philips Hue", KindIoT, false},
		// Locally administered bit set (0x02): iOS/Android Private Wi-Fi Address
		{"d2:ab:cd:ef:01:23", "d2:ab:cd:ef:01:23", "Private MAC", KindUnknown, true},
		// Incomplete / broadcast / multicast rejected
		{"(incomplete)", "", "", KindUnknown, false},
		{"ff:ff:ff:ff:ff:ff", "", "", KindUnknown, false},
		{"00:00:00:00:00:00", "", "", KindUnknown, false},
		{"01:00:5e:00:00:fb", "", "", KindUnknown, false},
	}

	for _, tc := range cases {
		mac := NormalizeMAC(tc.raw)
		if mac != tc.wantMAC {
			t.Errorf("NormalizeMAC(%q) = %q, want %q", tc.raw, mac, tc.wantMAC)
		}
		vendor, kind, rand := LookupVendor(tc.raw)
		if vendor != tc.wantVendor || kind != tc.wantKind || rand != tc.wantRand {
			t.Errorf("LookupVendor(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.raw, vendor, kind, rand, tc.wantVendor, tc.wantKind, tc.wantRand)
		}
	}
}

func TestInferDeviceKind(t *testing.T) {
	if got := InferDeviceKind("Prashanth-iPhone.local", "Apple", KindApple); got != KindPhone {
		t.Errorf("expected phone for iPhone, got %q", got)
	}
	if got := InferDeviceKind("Living-Room-AppleTV.local", "Apple", KindApple); got != KindTV {
		t.Errorf("expected tv for AppleTV, got %q", got)
	}
	if got := InferDeviceKind("raspi-400.local", "Raspberry Pi", KindServer); got != KindServer {
		t.Errorf("expected server for raspi-400, got %q", got)
	}
	if got := InferDeviceKind("front-door-cam", "Private MAC", KindUnknown); got != KindCamera {
		t.Errorf("expected camera for front-door-cam, got %q", got)
	}
	if got := InferDeviceKind("", "Sonos", KindAudio); got != KindAudio {
		t.Errorf("expected audio fallback from OUI, got %q", got)
	}
}

func TestARPParsers(t *testing.T) {
	t.Run("proc_net_arp", func(t *testing.T) {
		raw := `IP address       HW type     Flags       HW address            Mask     Device
10.0.2.253       0x1         0x2         a4:83:e7:12:34:56     *        eth0
10.0.2.10        0x1         0x0         00:00:00:00:00:00     *        eth0
10.0.2.125       0x1         0x2         dc:a6:32:aa:bb:cc     *        eth0
`
		got := map[string]string{}
		parseProcNetARP(strings.NewReader(raw), got)
		if got["10.0.2.253"] != "a4:83:e7:12:34:56" {
			t.Errorf("missing 10.0.2.253: %+v", got)
		}
		if _, ok := got["10.0.2.10"]; ok {
			t.Errorf("expected zero MAC to be skipped")
		}
		if got["10.0.2.125"] != "dc:a6:32:aa:bb:cc" {
			t.Errorf("missing 10.0.2.125: %+v", got)
		}
	})

	t.Run("macos_arp_an", func(t *testing.T) {
		raw := `? (10.0.2.1) at 4:18:d6:a:b:c on en0 ifscope [ethernet]
? (10.0.2.255) at ff:ff:ff:ff:ff:ff on en0 ifscope [ethernet]
? (10.0.2.50) at (incomplete) on en0 ifscope [ethernet]
`
		got := map[string]string{}
		parseArpAN(strings.NewReader(raw), got)
		if got["10.0.2.1"] != "04:18:d6:0a:0b:0c" {
			t.Errorf("expected zero-padded macOS MAC, got %+v", got)
		}
		if len(got) != 1 {
			t.Errorf("expected broadcast & incomplete entries ignored, got %+v", got)
		}
	})

	t.Run("linux_ip_neigh", func(t *testing.T) {
		raw := `10.0.2.20 dev eth0 lladdr 34:3e:a4:11:22:33 REACHABLE
fe80::1234 dev eth0 lladdr 00:11:32:44:55:66 STALE
10.0.2.21 dev eth0 FAILED
`
		got := map[string]string{}
		parseIPNeigh(strings.NewReader(raw), got)
		if got["10.0.2.20"] != "34:3e:a4:11:22:33" || got["fe80::1234"] != "00:11:32:44:55:66" {
			t.Errorf("unexpected ip neigh map: %+v", got)
		}
		if _, ok := got["10.0.2.21"]; ok {
			t.Errorf("expected FAILED entry ignored")
		}
	})

	t.Run("etc_hosts", func(t *testing.T) {
		raw := `127.0.0.1 localhost
10.0.2.10 nas.home nas # synology
10.0.2.11 10.0.2.11
`
		got := map[string]string{}
		parseEtcHosts(strings.NewReader(raw), got)
		if got["10.0.2.10"] != "nas.home" {
			t.Errorf("expected nas.home, got %+v", got)
		}
		if _, ok := got["127.0.0.1"]; ok {
			t.Errorf("expected localhost skipped")
		}
		if _, ok := got["10.0.2.11"]; ok {
			t.Errorf("expected raw IP echo skipped")
		}
	})
}

type fakeClientStore struct {
	clients []store.Client
}

func (f *fakeClientStore) Clients() ([]store.Client, error) {
	return append([]store.Client(nil), f.clients...), nil
}

func (f *fakeClientStore) UpdateClientDiscovery(id, hostname, displayName, mac, vendor, deviceType string) (bool, bool, error) {
	for i := range f.clients {
		if f.clients[i].ID != id {
			continue
		}
		c := &f.clients[i]
		updated := false
		renamed := false
		if hostname != "" && c.Hostname != hostname {
			c.Hostname = hostname
			updated = true
		}
		if mac != "" && c.MAC != mac {
			c.MAC = mac
			updated = true
		}
		if vendor != "" && c.Vendor != vendor {
			c.Vendor = vendor
			updated = true
		}
		if deviceType != "" && c.DeviceType != deviceType {
			c.DeviceType = deviceType
			updated = true
		}
		if c.Auto && displayName != "" && c.Name != displayName {
			c.Name = displayName
			renamed = true
			updated = true
		}
		return updated, renamed, nil
	}
	return false, false, nil
}

func TestSweepPriorityAndManualNamePreservation(t *testing.T) {
	fs := &fakeClientStore{
		clients: []store.Client{
			{ID: "c1", Name: "10.0.2.10", Auto: true, IPs: []string{"10.0.2.10"}},
			{ID: "c2", Name: "My Custom Mac", Auto: false, IPs: []string{"10.0.2.20"}},
			{ID: "c3", Name: "10.0.2.30", Auto: true, IPs: []string{"10.0.2.30"}},
			{ID: "c4", Name: "8.8.8.8", Auto: true, IPs: []string{"8.8.8.8"}}, // public IP: must not probe
		},
	}

	probedPublic := false
	d := &Discoverer{
		Store: fs,
		ReadARP: func(context.Context) map[string]string {
			return map[string]string{
				"10.0.2.10": "a4:83:e7:11:22:33", // Apple
				"10.0.2.20": "dc:a6:32:aa:bb:cc", // Raspberry Pi
				"10.0.2.30": "34:3e:a4:01:02:03", // Ring
			}
		},
		ReadHosts: func() map[string]string {
			return map[string]string{"10.0.2.30": "front-door-ring"}
		},
		LookupLocalIP: func(ip string) string {
			if ip == "10.0.2.20" {
				return "raspi-400.home"
			}
			return ""
		},
		LookupMDNS: func(_ context.Context, ip string, _ time.Duration) string {
			if ip == "8.8.8.8" {
				probedPublic = true
			}
			if ip == "10.0.2.10" {
				return "Prashanth-iPhone.local"
			}
			return ""
		},
		LookupPTR: func(_ context.Context, ip, _ string, _ time.Duration) string {
			if ip == "8.8.8.8" {
				probedPublic = true
			}
			return ""
		},
		RouterDNS: func() string { return "10.0.2.1:53" },
	}

	stats, err := d.Sweep(context.Background(), "")
	if err != nil {
		t.Fatalf("Sweep error: %v", err)
	}
	if probedPublic {
		t.Fatalf("public IP 8.8.8.8 should never be probed via mDNS/PTR")
	}
	if stats.Checked != 4 || stats.HostnamesFound != 3 || stats.MACsFound != 3 || stats.VendorsFound != 3 || stats.Renamed != 2 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	// c1 (auto=true): renamed from 10.0.2.10 -> Prashanth-iPhone (.local stripped), vendor=Apple, kind=phone
	c1 := fs.clients[0]
	if c1.Name != "Prashanth-iPhone" || c1.Hostname != "Prashanth-iPhone.local" || c1.Vendor != "Apple" || c1.DeviceType != KindPhone {
		t.Errorf("unexpected c1: %+v", c1)
	}
	// c2 (auto=false): manual name MUST be preserved, while MAC/vendor/hostname are populated
	c2 := fs.clients[1]
	if c2.Name != "My Custom Mac" || c2.Hostname != "raspi-400.home" || c2.Vendor != "Raspberry Pi" || c2.DeviceType != KindServer {
		t.Errorf("unexpected c2: %+v", c2)
	}
	// c3 (auto=true): renamed from /etc/hosts, vendor=Ring, kind=camera
	c3 := fs.clients[2]
	if c3.Name != "front-door-ring" || c3.Vendor != "Ring" || c3.DeviceType != KindCamera {
		t.Errorf("unexpected c3: %+v", c3)
	}
}
