package api

import (
	"encoding/json"
	"testing"

	mdns "github.com/miekg/dns"
	"github.com/blockerd-app/blockerd/internal/model"
)

func TestRemoteDNSNetworkAPI(t *testing.T) {
	h, st, dnsH, cache := testUpstreamsServer(t, nil)

	// Initially remote_dns is empty
	rec := call(h, "127.0.0.1", "GET", "/api/pfstatus", adminTok, "")
	if rec.Code != 200 {
		t.Fatalf("GET /api/pfstatus = %d %s", rec.Code, rec.Body)
	}
	var status model.NetStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.RemoteDNS != "" {
		t.Fatalf("initial remote_dns = %q, want empty", status.RemoteDNS)
	}

	// Put a cache entry to verify changing remote_dns flushes local cache
	msg := new(mdns.Msg)
	msg.SetQuestion("example.com.", mdns.TypeA)
	cache.Put("example.com|1|1", msg)

	// Enable remote forwarding to a LAN server (bare IP normalizes to :53)
	rec = call(h, "127.0.0.1", "POST", "/api/network", adminTok, `{"remote_dns":"192.168.1.50"}`)
	if rec.Code != 204 {
		t.Fatalf("POST /api/network set remote_dns = %d %s", rec.Code, rec.Body)
	}
	if got := dnsH.GetRemoteDNS(); got != "192.168.1.50:53" {
		t.Fatalf("live handler RemoteDNS = %q, want 192.168.1.50:53", got)
	}
	if saved, _ := st.Setting("remote_dns"); saved != "192.168.1.50:53" {
		t.Fatalf("saved remote_dns = %q, want 192.168.1.50:53", saved)
	}
	if cache.Len() != 0 {
		t.Fatalf("cache not flushed on remote_dns change: len=%d", cache.Len())
	}

	rec = call(h, "127.0.0.1", "GET", "/api/pfstatus", adminTok, "")
	_ = json.Unmarshal(rec.Body.Bytes(), &status)
	if status.RemoteDNS != "192.168.1.50:53" {
		t.Fatalf("GET /api/pfstatus remote_dns = %q, want 192.168.1.50:53", status.RemoteDNS)
	}

	// Loopback remote_dns is rejected (400) without disturbing current setting
	rec = call(h, "127.0.0.1", "POST", "/api/network", adminTok, `{"remote_dns":"127.0.0.1:53"}`)
	if rec.Code != 400 {
		t.Fatalf("loopback remote_dns status = %d, want 400", rec.Code)
	}
	if got := dnsH.GetRemoteDNS(); got != "192.168.1.50:53" {
		t.Fatalf("RemoteDNS changed after rejected request: %q", got)
	}

	// Clear remote_dns -> restores local filtering and deletes persisted setting
	rec = call(h, "127.0.0.1", "POST", "/api/network", adminTok, `{"remote_dns":""}`)
	if rec.Code != 204 {
		t.Fatalf("POST /api/network clear remote_dns = %d %s", rec.Code, rec.Body)
	}
	if got := dnsH.GetRemoteDNS(); got != "" {
		t.Fatalf("live handler RemoteDNS after clear = %q, want empty", got)
	}
	if saved, _ := st.Setting("remote_dns"); saved != "" {
		t.Fatalf("saved remote_dns after clear = %q, want empty", saved)
	}
}
