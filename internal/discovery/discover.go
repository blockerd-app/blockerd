package discovery

import (
	"context"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/blockerd-app/blockerd/internal/localdns"
	"github.com/blockerd-app/blockerd/internal/store"
	"github.com/miekg/dns"
)

// Info is the discovered identity metadata for a single client device.
type Info struct {
	Hostname   string `json:"hostname,omitempty"`
	Display    string `json:"display,omitempty"`
	MAC        string `json:"mac,omitempty"`
	Vendor     string `json:"vendor,omitempty"`
	DeviceType string `json:"device_type,omitempty"`
	Source     string `json:"source,omitempty"` // local-dns | mdns | router-ptr | hosts
}

// Stats summarizes a discovery sweep across clients.
type Stats struct {
	Checked        int   `json:"checked"`
	Updated        int   `json:"updated"`
	Renamed        int   `json:"renamed"`
	HostnamesFound int   `json:"hostnames_found"`
	MACsFound      int   `json:"macs_found"`
	VendorsFound   int   `json:"vendors_found"`
	DurationMs     int64 `json:"duration_ms"`
}

// ClientStore is the subset of *store.Store used by Discoverer.
type ClientStore interface {
	Clients() ([]store.Client, error)
	UpdateClientDiscovery(id, hostname, displayName, mac, vendor, deviceType string) (updated bool, renamed bool, err error)
}

// Discoverer resolves LAN client hostnames, MAC addresses, and IEEE OUI vendors
// without blocking the DNS hot path.
type Discoverer struct {
	Store          ClientStore
	LocalDNS       *localdns.Local
	IsSelfUpstream func(addr string) bool
	OnChange       func() // optional callback when any client metadata changed

	// Injectable hooks for deterministic testing. When nil, defaults are used.
	ReadARP       func(ctx context.Context) map[string]string
	ReadHosts     func() map[string]string
	LookupMDNS    func(ctx context.Context, ip string, timeout time.Duration) string
	LookupPTR     func(ctx context.Context, ip, server string, timeout time.Duration) string
	LookupLocalIP func(ip string) string
	RouterDNS     func() string

	MDNSTimeout   time.Duration
	PTRTimeout    time.Duration
	SweepTimeout  time.Duration
	MaxConcurrent int

	sweepMu     sync.Mutex
	triggerCh   chan struct{}
	triggerOnce sync.Once
}

func (d *Discoverer) initTrigger() {
	d.triggerOnce.Do(func() {
		d.triggerCh = make(chan struct{}, 1)
	})
}

// TriggerAsync requests a debounced background sweep without blocking the caller.
func (d *Discoverer) TriggerAsync() {
	if d == nil {
		return
	}
	d.initTrigger()
	select {
	case d.triggerCh <- struct{}{}:
	default:
	}
}

// Run performs an initial discovery sweep shortly after startup, then repeats
// every interval and whenever TriggerAsync is signaled (debounced).
func (d *Discoverer) Run(ctx context.Context, interval time.Duration) {
	if d == nil || d.Store == nil {
		return
	}
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	d.initTrigger()

	// Brief startup delay so DNS listeners and initial blocklists come up first.
	select {
	case <-time.After(4 * time.Second):
		_, _ = d.Sweep(ctx, "")
	case <-ctx.Done():
		return
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	const minTriggerGap = 15 * time.Second
	var lastSweep time.Time

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = d.Sweep(ctx, "")
			lastSweep = time.Now()
		case <-d.triggerCh:
			if wait := minTriggerGap - time.Since(lastSweep); wait > 0 {
				select {
				case <-time.After(wait):
				case <-ctx.Done():
					return
				}
			}
			_, _ = d.Sweep(ctx, "")
			lastSweep = time.Now()
		}
	}
}

// Sweep discovers hostnames, MAC addresses, and vendors for all known clients
// (or a single client when targetClientID != "") and persists any new metadata.
func (d *Discoverer) Sweep(parent context.Context, targetClientID string) (Stats, error) {
	var stats Stats
	if d == nil || d.Store == nil {
		return stats, nil
	}

	// Serialize sweeps so concurrent triggers or API clicks don't flood the LAN.
	d.sweepMu.Lock()
	defer d.sweepMu.Unlock()

	start := time.Now()
	sweepTimeout := d.SweepTimeout
	if sweepTimeout <= 0 {
		sweepTimeout = 8 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, sweepTimeout)
	defer cancel()

	clients, err := d.Store.Clients()
	if err != nil {
		return stats, err
	}
	if targetClientID != "" {
		var filtered []store.Client
		for _, c := range clients {
			if c.ID == targetClientID {
				filtered = append(filtered, c)
				break
			}
		}
		clients = filtered
	}
	if len(clients) == 0 {
		stats.DurationMs = time.Since(start).Milliseconds()
		return stats, nil
	}

	arpMap := d.readARP(ctx)
	hostsMap := d.readHosts()
	router := d.routerServer()

	concurrency := d.MaxConcurrent
	if concurrency <= 0 {
		concurrency = 8
	}
	sem := make(chan struct{}, concurrency)

	type probeRes struct {
		client store.Client
		info   Info
	}
	results := make([]probeRes, len(clients))
	var wg sync.WaitGroup
	for i, c := range clients {
		results[i].client = c
		if len(c.IPs) == 0 {
			continue
		}
		wg.Add(1)
		go func(idx int, cl store.Client) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			results[idx].info = d.probeClient(ctx, cl, arpMap, hostsMap, router)
		}(i, c)
	}
	wg.Wait()

	anyChanged := false
	for _, r := range results {
		stats.Checked++
		info := r.info
		if info.Hostname != "" {
			stats.HostnamesFound++
		}
		if info.MAC != "" {
			stats.MACsFound++
		}
		if info.Vendor != "" {
			stats.VendorsFound++
		}
		if info.Hostname == "" && info.MAC == "" && info.Vendor == "" && info.DeviceType == "" {
			continue
		}
		updated, renamed, err := d.Store.UpdateClientDiscovery(
			r.client.ID,
			info.Hostname,
			info.Display,
			info.MAC,
			info.Vendor,
			info.DeviceType,
		)
		if err != nil {
			continue
		}
		if updated {
			stats.Updated++
			anyChanged = true
		}
		if renamed {
			stats.Renamed++
			anyChanged = true
		}
	}

	if anyChanged && d.OnChange != nil {
		d.OnChange()
	}
	stats.DurationMs = time.Since(start).Milliseconds()
	return stats, nil
}

func (d *Discoverer) probeClient(ctx context.Context, cl store.Client, arpMap, hostsMap map[string]string, router string) Info {
	var info Info
	var ouiKind string

	// 1. Check MAC/vendor across all known IPs of this client (prefer real non-randomized MAC).
	for _, rawIP := range cl.IPs {
		ip := normalizeIP(rawIP)
		if ip == "" || !IsPrivateLAN(ip) {
			continue
		}
		if mac, ok := arpMap[ip]; ok && mac != "" {
			vendor, kind, randomized := LookupVendor(mac)
			if info.MAC == "" || (IsRandomizedMAC(info.MAC) && !randomized) {
				info.MAC = mac
				info.Vendor = vendor
				ouiKind = kind
			}
			if !randomized && vendor != "" {
				break
			}
		}
	}

	// Preserve existing MAC/vendor when inferring device kind even if device is momentarily out of ARP.
	if info.MAC == "" && cl.MAC != "" {
		if v, k, _ := LookupVendor(cl.MAC); v != "" {
			if info.Vendor == "" {
				info.Vendor = v
			}
			if ouiKind == "" {
				ouiKind = k
			}
		}
	}

	// 2. Discover hostname across IPs (priority: Local DNS -> mDNS PTR -> Router PTR -> /etc/hosts).
	for _, rawIP := range cl.IPs {
		ip := normalizeIP(rawIP)
		if ip == "" || !IsPrivateLAN(ip) {
			continue
		}
		if h := cleanHostname(d.lookupLocalDNS(ip), ip); h != "" {
			info.Hostname = h
			info.Source = "local-dns"
			break
		}
		if h := cleanHostname(d.lookupMDNS(ctx, ip), ip); h != "" {
			info.Hostname = h
			info.Source = "mdns"
			break
		}
		if router != "" {
			if h := cleanHostname(d.lookupPTR(ctx, ip, router), ip); h != "" {
				info.Hostname = h
				info.Source = "router-ptr"
				break
			}
		}
		if h := cleanHostname(hostsMap[ip], ip); h != "" {
			info.Hostname = h
			info.Source = "hosts"
			break
		}
	}

	if info.Hostname != "" {
		info.Display = DisplayName(info.Hostname)
	}

	// Infer device type combining newly discovered or previously known hostname + vendor.
	effectiveHost := info.Hostname
	if effectiveHost == "" {
		effectiveHost = cl.Hostname
	}
	if effectiveHost == "" && !cl.Auto {
		effectiveHost = cl.Name
	}
	effectiveVendor := info.Vendor
	if effectiveVendor == "" {
		effectiveVendor = cl.Vendor
	}
	info.DeviceType = InferDeviceKind(effectiveHost, effectiveVendor, ouiKind)
	return info
}

func (d *Discoverer) readARP(ctx context.Context) map[string]string {
	if d.ReadARP != nil {
		return d.ReadARP(ctx)
	}
	return ReadARPTable(ctx)
}

func (d *Discoverer) readHosts() map[string]string {
	if d.ReadHosts != nil {
		return d.ReadHosts()
	}
	return ReadEtcHosts("")
}

func (d *Discoverer) lookupLocalDNS(ip string) string {
	if d.LookupLocalIP != nil {
		return d.LookupLocalIP(ip)
	}
	if d.LocalDNS != nil {
		return d.LocalDNS.ReverseIP(ip)
	}
	return ""
}

func (d *Discoverer) lookupMDNS(ctx context.Context, ip string) string {
	timeout := d.MDNSTimeout
	if timeout <= 0 {
		timeout = 600 * time.Millisecond
	}
	if d.LookupMDNS != nil {
		return d.LookupMDNS(ctx, ip, timeout)
	}
	return localdns.LookupMDNSPTR(ctx, ip, timeout)
}

func (d *Discoverer) routerServer() string {
	var cand string
	if d.RouterDNS != nil {
		cand = strings.TrimSpace(d.RouterDNS())
	} else if d.LocalDNS != nil {
		cand = strings.TrimSpace(d.LocalDNS.Config().Upstream)
	}
	if cand == "" {
		return ""
	}
	if !strings.Contains(cand, ":") || (strings.Count(cand, ":") > 1 && !strings.HasPrefix(cand, "[")) {
		cand = net.JoinHostPort(cand, "53")
	}
	if d.IsSelfUpstream != nil && d.IsSelfUpstream(cand) {
		return ""
	}
	return cand
}

func (d *Discoverer) lookupPTR(ctx context.Context, ip, server string) string {
	timeout := d.PTRTimeout
	if timeout <= 0 {
		timeout = 800 * time.Millisecond
	}
	if d.LookupPTR != nil {
		return d.LookupPTR(ctx, ip, server, timeout)
	}
	return queryPTR(ctx, ip, server, timeout)
}

func queryPTR(ctx context.Context, ip, server string, timeout time.Duration) string {
	arpa, err := dns.ReverseAddr(ip)
	if err != nil {
		return ""
	}
	msg := new(dns.Msg)
	msg.SetQuestion(arpa, dns.TypePTR)
	msg.RecursionDesired = true

	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c := &dns.Client{Net: "udp", Timeout: timeout}
	resp, _, err := c.ExchangeContext(pctx, msg, server)
	if err != nil || resp == nil || resp.Rcode != dns.RcodeSuccess {
		return ""
	}
	for _, rr := range resp.Answer {
		if ptr, ok := rr.(*dns.PTR); ok {
			if name := strings.TrimSuffix(strings.TrimSpace(ptr.Ptr), "."); name != "" {
				return name
			}
		}
	}
	return ""
}

// IsPrivateLAN reports whether ipStr is a non-loopback LAN/private/link-local/ULA/CGNAT IP.
// Public WAN IPs and loopback addresses return false so discovery never probes the internet.
func IsPrivateLAN(ipStr string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil || ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	if ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	// RFC 6598 Carrier-Grade NAT / Tailscale (100.64.0.0/10)
	if v4 := ip.To4(); v4 != nil && v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
		return true
	}
	return false
}

// DisplayName formats a discovered hostname into a clean human-readable client name.
// It strips trailing ".local" suffixes (Bonjour/mDNS) while preserving other domains.
func DisplayName(hostname string) string {
	h := strings.TrimSuffix(strings.TrimSpace(hostname), ".")
	if len(h) > 6 && strings.EqualFold(h[len(h)-6:], ".local") {
		h = h[:len(h)-6]
	}
	return strings.TrimSpace(h)
}

func cleanHostname(raw, ip string) string {
	s := strings.TrimSuffix(strings.TrimSpace(raw), ".")
	if s == "" || len(s) > 128 {
		return ""
	}
	if strings.ContainsAny(s, " \t\r\n/") {
		return ""
	}
	low := strings.ToLower(s)
	switch low {
	case "localhost", "localhost.localdomain", "broadcasthost", "ip6-localhost", "ip6-loopback", "unknown", "?", "(none)":
		return ""
	}
	if strings.HasSuffix(low, ".in-addr.arpa") || strings.HasSuffix(low, ".ip6.arpa") {
		return ""
	}
	if net.ParseIP(s) != nil || s == ip {
		return ""
	}
	return s
}
