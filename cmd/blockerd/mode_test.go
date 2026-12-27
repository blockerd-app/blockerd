package main

import "testing"

func TestResolveMode(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		httpAddr  string
		advertise bool
		pfLanIf   string
		want      string
		wantErr   bool
	}{
		{"explicit standalone", "standalone", "0.0.0.0:8553", true, "en0", "standalone", false},
		{"explicit server", "server", "127.0.0.1:8553", false, "", "server", false},
		{"auto loopback", "auto", "127.0.0.1:8553", false, "", "standalone", false},
		{"auto localhost", "auto", "localhost:8553", false, "", "standalone", false},
		{"auto ipv6 loopback", "auto", "[::1]:8553", false, "", "standalone", false},
		{"auto lan bind", "auto", "0.0.0.0:8553", false, "", "server", false},
		{"auto advertise", "auto", "127.0.0.1:8553", true, "", "server", false},
		{"auto pf-lan-if", "auto", "127.0.0.1:8553", false, "en0", "server", false},
		{"invalid mode", "cluster", "127.0.0.1:8553", false, "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveMode(tc.raw, tc.httpAddr, tc.advertise, tc.pfLanIf)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("resolveMode(%q, %q, %v, %q) = %q, want %q", tc.raw, tc.httpAddr, tc.advertise, tc.pfLanIf, got, tc.want)
			}
		})
	}
}

func TestLookupEnv(t *testing.T) {
	t.Run("reads BLOCKERD_ variable", func(t *testing.T) {
		t.Setenv("BLOCKERD_ALLOWED_HOSTS", "dns.example.com")
		if got := env("BLOCKERD_ALLOWED_HOSTS", ""); got != "dns.example.com" {
			t.Fatalf("got %q, want dns.example.com", got)
		}
	})
	t.Run("default when unset", func(t *testing.T) {
		t.Setenv("BLOCKERD_PQ_TLS", "")
		if got := env("BLOCKERD_PQ_TLS", "hybrid"); got != "hybrid" {
			t.Fatalf("got %q, want hybrid", got)
		}
	})
}
