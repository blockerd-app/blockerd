package dns

import (
	"errors"
	"log"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/blockerd-app/blockerd/internal/localdns"
	"github.com/blockerd-app/blockerd/internal/model"
)

// Names browsers/OSes use to detect a filtering resolver; answering NXDOMAIN
// makes them fall back to system DNS instead of bypassing us with DoH/Relay.
var canary = map[string]bool{
	"use-application-dns.net": true,
	"mask.icloud.com":         true,
	"mask-h2.icloud.com":      true,
}

// IsCanary reports whether name is a built-in browser/OS DoH/Private Relay canary domain.
func IsCanary(name string) bool {
	return canary[strings.ToLower(strings.TrimSuffix(name, "."))]
}

type Matcher interface {
	Check(domain, client string) bool
}

type safeSearchMatcher interface {
	SafeSearchTarget(domain, client string) string
}

type resolveResult struct {
	resp    *mdns.Msg
	up      string
	noCache bool
}

type Handler struct {
	Matcher              Matcher
	LocalDNS             *localdns.Local                         // optional custom local records, localhost, mDNS, and LAN conditional forwarding
	Upstreams            []string                                // "ip:port" or DoH "https://..." URLs, asked first (unless DomainDNS matches)
	SystemDNS            func() []string                         // current system resolvers ("ip:port"), fallback on failure/NXDOMAIN/no-answer; nil = off
	DomainDNS            func(string) []string                   // per-domain resolvers ("ip:port") e.g. /etc/resolver/* & VPN split-DNS, asked first; nil = off
	SyncThreatCheck      func(domain, qtype, client string) bool // optional fast (<50µs) licensed auto-block check; nil = off
	DisableCaptivePortal bool                                    // true in server mode: handle captive-portal probe domains via normal cache + upstreams
	IsSelfUpstream       func(addr string) bool                  // optional predicate rejecting upstreams that point back to this handler
	Cache                *Cache
	RateLimiter          *RateLimiter // optional per-client token-bucket DNS RRL; nil = off
	MaxUpstreamInflight  int          // max concurrent upstream cache-miss resolutions (0 = unlimited)
	OnQuery              func(model.Query)
	OnUpstreamFail       func(domain string) // optional callback invoked when all upstreams fail (SERVFAIL)
	SlowMs               int                 // log queries slower than this many ms (0 = off)
	WorkerPool           *WorkerPool // optional custom worker pool for async cache and log writes

	poolInit       sync.Once
	pool           *WorkerPool
	upSemInit      sync.Once
	upSem          chan struct{}
	upRejected     atomic.Uint64
	metrics        Metrics
	inflight       sync.Map                   // cache keys being refreshed in the background
	flight         flightGroup[resolveResult] // coalesces concurrent cold cache misses
	udpPool        udpPool                    // reusable connected UDP sockets per upstream
	rttMu          sync.RWMutex
	rttMap         sync.Map               // upstream (string) -> *atomic.Int64 (smoothed RTT ns)
	sysDown        map[string]time.Time   // system resolvers skipped until this time after a failure
	loopDown       map[string]time.Time   // resolvers caught in a forwarding loop; skipped even by forced lookups
	outboundActive atomic.Int32           // fast path guard: >0 while any outbound query is in flight
	outboundMu     sync.Mutex             // protects outboundCalls
	outboundCalls  map[string]map[string]int
	loopWarnMu     sync.Mutex
	loopWarned     map[string]time.Time
	remoteDNS      atomic.Pointer[string] // lock-free read on every query; non-empty forwards to remote Blocker
	remoteDownNs   atomic.Int64           // unix nano until unreachable remote server is skipped
	captiveUntilNs atomic.Int64           // unix nano until SystemDNS is tried first (public upstreams blocked by captive Wi-Fi)
}

const (
	systemTimeout       = 400 * time.Millisecond
	systemHedgeDelay    = 100 * time.Millisecond
	systemBackoff       = 60 * time.Second
	loopBackoff         = 5 * time.Minute
	captiveTimeout      = 1000 * time.Millisecond
	captiveFallbackHold = 15 * time.Second
	domainTimeout       = 1000 * time.Millisecond
	remoteTimeout       = 1500 * time.Millisecond
	remoteBackoff       = 10 * time.Second
)

func (h *Handler) getPool() *WorkerPool {
	h.poolInit.Do(func() {
		if h.WorkerPool != nil {
			h.pool = h.WorkerPool
		} else {
			h.pool = NewWorkerPool(4, 8192)
		}
	})
	return h.pool
}

func (h *Handler) enqueueJob(job Job) {
	if p := h.getPool(); p != nil {
		p.Submit(job)
	}
}

func (h *Handler) acquireUpstreamSlot() (func(), bool) {
	if h.MaxUpstreamInflight <= 0 {
		return func() {}, true
	}
	h.upSemInit.Do(func() {
		h.upSem = make(chan struct{}, h.MaxUpstreamInflight)
	})
	select {
	case h.upSem <- struct{}{}:
		return func() { <-h.upSem }, true
	default:
		timer := time.NewTimer(250 * time.Millisecond)
		defer timer.Stop()
		select {
		case h.upSem <- struct{}{}:
			return func() { <-h.upSem }, true
		case <-timer.C:
			h.upRejected.Add(1)
			return nil, false
		}
	}
}

// UpstreamRejected returns how many upstream misses were shed due to MaxUpstreamInflight saturation.
func (h *Handler) UpstreamRejected() uint64 { return h.upRejected.Load() }

// Close gracefully stops the worker pool, drains pending jobs, and closes pooled upstream sockets.
func (h *Handler) Close() error {
	h.udpPool.Close()
	// Ensure poolInit has finished before reading h.pool (no-op if already initialized).
	h.poolInit.Do(func() {})
	if h.pool != nil {
		h.pool.Close()
	}
	return nil
}

func (h *Handler) ServeDNS(w mdns.ResponseWriter, r *mdns.Msg) {
	start := time.Now()
	if len(r.Question) != 1 {
		m := new(mdns.Msg)
		m.SetRcode(r, mdns.RcodeFormatError)
		_ = w.WriteMsg(m)
		return
	}
	q := r.Question[0]
	name := strings.TrimSuffix(strings.ToLower(q.Name), ".")
	client := clientIP(w)
	key := name + "|" + strconv.Itoa(int(q.Qtype)) + "|" + strconv.Itoa(int(q.Qclass))

	// Break 1-hop (self) and 2-hop (BlockerD -> router -> BlockerD) forwarding
	// loops immediately on the first bounced packet without recursing or
	// flooding the query log.
	if h.outboundActive.Load() > 0 {
		if loopedUp := h.detectOutboundLoop(key, client); loopedUp != "" {
			h.markLoopDown(loopedUp, name, client)
			h.metrics.ServFail.Add(1)
			h.metrics.ObserveDuration(time.Since(start))
			m := new(mdns.Msg)
			m.SetRcode(r, mdns.RcodeServerFailure)
			reply(w, r, m)
			return
		}
	}

	// Captive-portal probes (e.g. captive.apple.com) must bypass remote forwarding,
	// blocklists, and DNS cache and ask the current Wi-Fi's DHCP/system DNS first
	// so hotel/airport/guest Wi-Fi login windows always appear immediately.
	// Disabled in server mode where LAN clients should use normal cache + upstreams.
	if !h.DisableCaptivePortal && IsCaptivePortalDomain(name) {
		ev := model.Query{Time: start, Domain: name, QType: mdns.TypeToString[q.Qtype], Client: client}
		resp, up := h.resolveCaptive(r.Copy())
		ev.Upstream = up
		via := "captive " + up
		defer func() {
			dur := time.Since(start)
			h.metrics.ObserveDuration(dur)
			ev.Millis = float64(dur.Microseconds()) / 1000
			h.enqueueJob(&LogWriteJob{Query: ev, SlowMs: h.SlowMs, Via: via, OnQuery: h.OnQuery})
		}()
		if resp == nil {
			h.metrics.ServFail.Add(1)
			m := new(mdns.Msg)
			m.SetRcode(r, mdns.RcodeServerFailure)
			reply(w, r, m)
			return
		}
		h.metrics.Allowed.Add(1)
		h.metrics.UpstreamForwarded.Add(1)
		ev.Answer = extractAnswer(resp)
		reply(w, r, resp)
		return
	}

	// Remote forward mode: when this local daemon is forwarding DNS to a remote
	// Blocker server (e.g. a Raspberry Pi on the LAN), bypass local blocking,
	// local cache, and local query logging so the remote server owns all
	// filtering, categories, per-client rules, and query logs. Per-domain VPN /
	// /etc/resolver/* split-DNS still takes precedence, and if the remote server
	// is unreachable (e.g. away from home), fall back to normal resolution so
	// the device never loses internet access.
	if remote := h.GetRemoteDNS(); remote != "" {
		var domUps []string
		if h.DomainDNS != nil {
			domUps = h.DomainDNS(name)
		}
		if len(domUps) > 0 {
			if domResp, _ := h.resolveServers(r, domUps, " (domain)", domainTimeout); domResp != nil {
				reply(w, r, domResp)
				return
			}
		}
		if !h.remoteSkipped() {
			if resp, err := h.askRemote(r.Copy(), remote, remoteTimeout); err == nil && resp != nil {
				// If the remote Blocker server returned NXDOMAIN or no answer (and it is
				// neither a blocked 0.0.0.0/:: sinkhole nor an HTTPS/SVCB NODATA reply),
				// fall back to any local non-127.0.0.1 VPN loopback DNS stub (e.g. 127.0.0.5)
				// so corporate hosts not listed in /etc/resolver/* still resolve.
				if !hasAnswer(resp) && !isServiceBindingNoData(r, resp) {
					if vpnStubs := h.vpnLoopbackSystemResolvers(); len(vpnStubs) > 0 {
						if sysResp, _ := h.resolveServers(r, vpnStubs, " (vpn-fallback)", domainTimeout); hasAnswer(sysResp) {
							reply(w, r, sysResp)
							return
						}
					}
				}
				reply(w, r, resp)
				return
			}
			h.markRemoteDown()
		}
		resp, _, _ := h.resolveWith(r, domUps)
		if resp == nil {
			m := new(mdns.Msg)
			m.SetRcode(r, mdns.RcodeServerFailure)
			reply(w, r, m)
			return
		}
		reply(w, r, resp)
		return
	}

	if h.RateLimiter != nil && !h.RateLimiter.Allow(client) {
		h.metrics.RateLimited.Add(1)
		h.metrics.ObserveDuration(time.Since(start))
		m := new(mdns.Msg)
		m.SetRcode(r, mdns.RcodeRefused)
		reply(w, r, m)
		return
	}

	ev := model.Query{Time: start, Domain: name, QType: mdns.TypeToString[q.Qtype], Client: client}
	via := ""
	defer func() {
		dur := time.Since(start)
		h.metrics.ObserveDuration(dur)
		ev.Millis = float64(dur.Microseconds()) / 1000
		// Offload query event logging and slow query checks to background worker
		h.enqueueJob(&LogWriteJob{
			Query:   ev,
			SlowMs:  h.SlowMs,
			Via:     via,
			OnQuery: h.OnQuery,
		})
	}()

	// Admin-defined local DNS records (A, AAAA, CNAME, wildcards, auto-PTR)
	// and built-in localhost take priority over blocklists and upstream cache.
	if h.LocalDNS != nil {
		if kind, resp, ok := h.LocalDNS.ServeRecordMsg(w, r); ok {
			h.metrics.Allowed.Add(1)
			ev.Upstream = string(kind)
			via = string(kind)
			ev.Answer = extractAnswer(resp)
			return
		}
	}

	if canary[name] {
		h.metrics.Blocked.Add(1)
		ev.Blocked, via = true, "canary"
		m := new(mdns.Msg)
		m.SetRcode(r, mdns.RcodeNameError)
		reply(w, r, m)
		return
	}
	if h.Matcher.Check(name, ev.Client) {
		h.metrics.Blocked.Add(1)
		ev.Blocked, via = true, "blocked"
		reply(w, r, sinkhole(r, q))
		return
	}
	if h.SyncThreatCheck != nil && h.SyncThreatCheck(name, ev.QType, ev.Client) {
		h.metrics.Blocked.Add(1)
		ev.Blocked, via = true, "ai-threat"
		reply(w, r, sinkhole(r, q))
		return
	}

	// SafeSearch & YouTube Restricted Mode DNS enforcement: rewrite matching
	// search/video hostnames to their official SafeSearch CNAME target.
	if ssm, ok := h.Matcher.(safeSearchMatcher); ok {
		if target := ssm.SafeSearchTarget(name, ev.Client); target != "" {
			if resp, cached, handled := h.resolveSafeSearch(r, q, target); handled {
				ev.Upstream = "safesearch (" + target + ")"
				ev.Cached = cached
				via = ev.Upstream
				if resp == nil {
					if h.OnUpstreamFail != nil {
						h.OnUpstreamFail(name)
					}
					h.metrics.ServFail.Add(1)
					m := new(mdns.Msg)
					m.SetRcode(r, mdns.RcodeServerFailure)
					reply(w, r, m)
					return
				}
				h.metrics.Allowed.Add(1)
				if cached {
					h.metrics.Cached.Add(1)
				} else {
					h.metrics.UpstreamForwarded.Add(1)
				}
				ev.Answer = extractAnswer(resp)
				reply(w, r, resp)
				return
			}
		}
	}

	// Look up per-domain resolvers before reading cache so that a TTL refresh
	// (e.g. WireGuard connect/disconnect or /etc/resolver/* change) can evict
	// stale cache entries before we serve them.
	var domUps []string
	if h.DomainDNS != nil {
		domUps = h.DomainDNS(name)
	}

	// Dynamic local DNS (*.local mDNS, LAN conditional forwarding, single-label
	// guard when no OS fallback exists) runs when no VPN/per-domain resolver matched.
	// Explicit admin conditional forwarding rules always win, even over OS
	// per-domain resolvers (/etc/resolver/*, VPN split-DNS).
	if h.LocalDNS != nil && (len(domUps) == 0 || h.LocalDNS.HasRule(name)) {
		if kind, resp, ok := h.LocalDNS.ServeDynamicMsg(w, r, h.SystemDNS == nil); ok {
			if resp != nil && resp.Rcode == mdns.RcodeServerFailure {
				h.metrics.ServFail.Add(1)
			} else {
				h.metrics.Allowed.Add(1)
			}
			ev.Upstream = string(kind)
			via = string(kind)
			ev.Answer = extractAnswer(resp)
			return
		}
	}

	if c, st := h.Cache.Get(key); c != nil {
		h.metrics.Cached.Add(1)
		h.metrics.Allowed.Add(1)
		c.Id = r.Id
		ev.Cached, via = true, "cache"
		ev.Answer = extractAnswer(c)
		if st == Prefetch || st == Stale {
			via = "cache (refreshing)"
			h.refreshAsync(key, r)
		}
		reply(w, r, c)
		return
	}
	flightKey := key
	if len(domUps) > 0 {
		flightKey = key + "|d:" + strings.Join(domUps, ",")
	}
	res, shared := h.flight.Do(flightKey, func() resolveResult {
		release, ok := h.acquireUpstreamSlot()
		if !ok {
			return resolveResult{}
		}
		defer release()
		resp, up, noCache := h.resolveWith(r.Copy(), domUps)
		return resolveResult{resp: resp, up: up, noCache: noCache}
	})
	via = "upstream " + res.up
	ev.Upstream = res.up
	if res.resp == nil {
		h.metrics.ServFail.Add(1)
		m := new(mdns.Msg)
		m.SetRcode(r, mdns.RcodeServerFailure)
		reply(w, r, m)
		return
	}
	h.metrics.Allowed.Add(1)
	ev.Answer = extractAnswer(res.resp)
	resp := res.resp.Copy()
	resp.Id = r.Id
	if len(resp.Question) == 1 && resp.Question[0].Name != q.Name {
		resp.Question[0].Name = q.Name
	}
	if !shared {
		h.metrics.UpstreamForwarded.Add(1)
		if res.noCache {
			reply(w, r, resp)
			return
		}
		// Copy response for cache write before replying so reply (and possible UDP truncation)
		// never races or mutates the cached record.
		cachedMsg := res.resp.Copy()
		// Reply immediately to client without waiting for cache or log writes!
		reply(w, r, resp)
		// Offload cache write to background worker
		h.enqueueJob(&CacheWriteJob{Cache: h.Cache, Key: key, Msg: cachedMsg})
		return
	}
	h.metrics.Coalesced.Add(1)
	via = "coalesced " + res.up
	reply(w, r, resp)
}

// resolveSafeSearch answers a query for a SafeSearch-enforced domain by returning
// a CNAME to target plus the resolved A/AAAA records of target. For HTTPS/SVCB it
// returns empty NOERROR so browsers follow the A/AAAA SafeSearch CNAME rather than
// bypassing via HTTPS service binding records.
func (h *Handler) resolveSafeSearch(r *mdns.Msg, q mdns.Question, target string) (*mdns.Msg, bool, bool) {
	targetFQDN := mdns.Fqdn(target)
	cnameRR := &mdns.CNAME{
		Hdr:    mdns.RR_Header{Name: q.Name, Rrtype: mdns.TypeCNAME, Class: mdns.ClassINET, Ttl: 300},
		Target: targetFQDN,
	}
	switch q.Qtype {
	case mdns.TypeHTTPS, mdns.TypeSVCB:
		m := new(mdns.Msg)
		m.SetReply(r)
		m.RecursionAvailable = true
		return m, true, true
	case mdns.TypeCNAME:
		m := new(mdns.Msg)
		m.SetReply(r)
		m.RecursionAvailable = true
		m.Answer = []mdns.RR{cnameRR}
		return m, true, true
	case mdns.TypeA, mdns.TypeAAAA:
		targetKey := target + "|" + strconv.Itoa(int(q.Qtype)) + "|" + strconv.Itoa(int(q.Qclass))
		var upResp *mdns.Msg
		cached := false
		if h.Cache != nil {
			if c, st := h.Cache.Get(targetKey); c != nil {
				upResp = c
				cached = true
				if st == Prefetch || st == Stale {
					tReq := new(mdns.Msg)
					tReq.SetQuestion(targetFQDN, q.Qtype)
					tReq.RecursionDesired = true
					h.refreshAsync(targetKey, tReq)
				}
			}
		}
		if upResp == nil {
			tReq := new(mdns.Msg)
			tReq.SetQuestion(targetFQDN, q.Qtype)
			tReq.RecursionDesired = true
			res, _ := h.flight.Do("ss|"+targetKey, func() resolveResult {
				release, ok := h.acquireUpstreamSlot()
				if !ok {
					return resolveResult{}
				}
				defer release()
				resp, up, noCache := h.resolveWith(tReq, nil)
				return resolveResult{resp: resp, up: up, noCache: noCache}
			})
			upResp = res.resp
			if upResp != nil && !res.noCache && h.Cache != nil {
				h.enqueueJob(&CacheWriteJob{Cache: h.Cache, Key: targetKey, Msg: upResp.Copy()})
			}
		}
		if upResp == nil {
			return nil, false, true
		}
		m := new(mdns.Msg)
		m.SetReply(r)
		m.RecursionAvailable = true
		m.Rcode = upResp.Rcode
		m.Answer = make([]mdns.RR, 0, 1+len(upResp.Answer))
		m.Answer = append(m.Answer, cnameRR)
		for _, rr := range upResp.Answer {
			m.Answer = append(m.Answer, mdns.Copy(rr))
		}
		return m, cached, true
	default:
		return nil, false, false
	}
}

// refreshAsync re-resolves a name in the background (one refresh per key at a time).
func (h *Handler) refreshAsync(key string, r *mdns.Msg) {
	if _, busy := h.inflight.LoadOrStore(key, struct{}{}); busy {
		return
	}
	req := r.Copy()
	go func() {
		defer h.inflight.Delete(key)
		if resp, _ := h.resolve(req); resp != nil {
			h.enqueueJob(&CacheWriteJob{Cache: h.Cache, Key: key, Msg: resp})
		}
	}()
}

// ProbeResult holds the result of a read-only diagnostic DNS resolution.
type ProbeResult struct {
	Answers  []string `json:"answers"`
	Rcode    string   `json:"rcode"`
	Upstream string   `json:"upstream,omitempty"`
	Millis   float64  `json:"ms"`
	Error    string   `json:"error,omitempty"`
}

// PeekCache inspects the DNS cache for (name, qtype) without modifying it or triggering a refresh.
func (h *Handler) PeekCache(name string, qtype uint16) (answers []string, state string, rcode string, ttlSec int, hit bool) {
	if h == nil || h.Cache == nil {
		return nil, "miss", "", 0, false
	}
	key := strings.ToLower(strings.TrimSuffix(name, ".")) + "|" + strconv.Itoa(int(qtype)) + "|" + strconv.Itoa(int(mdns.ClassINET))
	msg, st, rem := h.Cache.Inspect(key)
	if msg == nil || st == Miss {
		return nil, "miss", "", 0, false
	}
	switch st {
	case Fresh:
		state = "fresh"
	case Prefetch:
		state = "prefetch"
	case Stale:
		state = "stale"
	default:
		state = "miss"
	}
	return extractAnswerList(msg), state, mdns.RcodeToString[msg.Rcode], rem, true
}

// ProbeResolve performs a live diagnostic upstream lookup for (name, qtype) without
// writing to the query log or altering DNS cache/metrics.
func (h *Handler) ProbeResolve(name string, qtype uint16) ProbeResult {
	if h == nil {
		return ProbeResult{Error: "DNS handler unavailable"}
	}
	start := time.Now()
	req := new(mdns.Msg)
	req.SetQuestion(mdns.Fqdn(strings.ToLower(strings.TrimSuffix(name, "."))), qtype)
	req.RecursionDesired = true

	var domUps []string
	if h.DomainDNS != nil {
		domUps = h.DomainDNS(strings.ToLower(strings.TrimSuffix(name, ".")))
	}
	resp, up, _ := h.resolveWith(req, domUps)
	ms := float64(time.Since(start).Microseconds()) / 1000
	if resp == nil {
		return ProbeResult{
			Rcode:    "SERVFAIL",
			Upstream: up,
			Millis:   ms,
			Error:    "No response from upstream DNS servers",
		}
	}
	return ProbeResult{
		Answers:  extractAnswerList(resp),
		Rcode:    mdns.RcodeToString[resp.Rcode],
		Upstream: up,
		Millis:   ms,
	}
}

func extractAnswerList(resp *mdns.Msg) []string {
	s := extractAnswer(resp)
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ", ")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// hasAnswer reports whether a DNS response succeeded with at least one answer record.
func hasAnswer(resp *mdns.Msg) bool {
	return resp != nil && resp.Rcode == mdns.RcodeSuccess && len(resp.Answer) > 0
}

// extractAnswer produces a concise comma-separated summary of resolved IPs / targets
// (up to 4 values) for the Query Inspection Log tooltip.
func extractAnswer(resp *mdns.Msg) string {
	if resp == nil {
		return ""
	}
	const maxItems = 4
	var ips []string
	var others []string
	seen := make(map[string]bool, 4)
	add := func(dst *[]string, val string) {
		val = strings.TrimSuffix(strings.TrimSpace(val), ".")
		if val == "" || seen[val] || len(*dst) >= maxItems {
			return
		}
		seen[val] = true
		*dst = append(*dst, val)
	}
	for _, rr := range resp.Answer {
		switch v := rr.(type) {
		case *mdns.A:
			add(&ips, v.A.String())
		case *mdns.AAAA:
			add(&ips, v.AAAA.String())
		case *mdns.HTTPS:
			for _, kv := range v.Value {
				switch h := kv.(type) {
				case *mdns.SVCBIPv4Hint:
					for _, ip := range h.Hint {
						add(&ips, ip.String())
					}
				case *mdns.SVCBIPv6Hint:
					for _, ip := range h.Hint {
						add(&ips, ip.String())
					}
				}
			}
		case *mdns.CNAME:
			add(&others, v.Target)
		case *mdns.PTR:
			add(&others, v.Ptr)
		case *mdns.MX:
			add(&others, v.Mx)
		case *mdns.SRV:
			add(&others, v.Target)
		}
	}
	list := ips
	if len(list) == 0 {
		list = others
	}
	if len(list) > 0 {
		out := strings.Join(list, ", ")
		if len(out) > 160 {
			out = out[:157] + "..."
		}
		return out
	}
	if resp.Rcode != mdns.RcodeSuccess {
		if s := mdns.RcodeToString[resp.Rcode]; s != "" {
			return s
		}
	}
	return ""
}

// isServiceBindingNoData reports whether resp is a valid empty NOERROR
// response to an HTTPS (65) or SVCB (64) query. Routers and LAN/VPN system
// resolvers rarely serve these records and frequently drop them, so falling
// back to SystemDNS would only add timeout latency.
func isServiceBindingNoData(r, resp *mdns.Msg) bool {
	if resp == nil || resp.Rcode != mdns.RcodeSuccess || len(r.Question) == 0 {
		return false
	}
	qt := r.Question[0].Qtype
	return qt == mdns.TypeHTTPS || qt == mdns.TypeSVCB
}

// resolve asks per-domain resolvers first when configured for the queried name
// (e.g. macOS /etc/resolver/* or WireGuard/VPN split-DNS). Otherwise it asks
// configured upstreams first (e.g. DoH or public resolvers), and when upstreams
// fail, return NXDOMAIN / non-success, or return NOERROR with no answer records
// (such as local or corporate internal hostnames), it falls back to the OS
// system resolvers. A failed system/domain resolver is skipped for a few
// seconds, so a dead one costs one timeout, not one per query.
func (h *Handler) resolve(r *mdns.Msg) (*mdns.Msg, string) {
	var domUps []string
	if h.DomainDNS != nil && len(r.Question) > 0 {
		name := strings.TrimSuffix(strings.ToLower(r.Question[0].Name), ".")
		domUps = h.DomainDNS(name)
	}
	resp, up, _ := h.resolveWith(r, domUps)
	return resp, up
}

// resolveCaptive resolves captive-portal probe/login hostnames by asking the
// OS's current DHCP/system DNS servers first (ignoring stale backoff), falling
// back to configured upstreams only if no system resolver answers.
func (h *Handler) resolveCaptive(r *mdns.Msg) (*mdns.Msg, string) {
	if h.SystemDNS != nil {
		if servers := h.SystemDNS(); len(servers) > 0 {
			if resp, up := h.resolveServersForce(r, servers, " (captive)", captiveTimeout); resp != nil {
				return resp, up
			}
		}
	}
	return h.forward(r)
}

func (h *Handler) inCaptiveFallback() bool {
	until := h.captiveUntilNs.Load()
	return until > 0 && time.Now().UnixNano() < until
}

func (h *Handler) markCaptiveFallback() {
	h.captiveUntilNs.Store(time.Now().Add(captiveFallbackHold).UnixNano())
}

func (h *Handler) resolveWith(r *mdns.Msg, domUps []string) (*mdns.Msg, string, bool) {
	if len(domUps) > 0 {
		if domResp, domUp := h.resolveServers(r, domUps, " (domain)", domainTimeout); domResp != nil {
			return domResp, domUp, false
		}
	}
	// When public upstreams were just dropped/blocked (e.g. unauthenticated captive
	// portal Wi-Fi), ask the local DHCP/system DNS first for captiveFallbackHold
	// and skip caching so captive-hijacked IPs don't stick after sign-in.
	if h.inCaptiveFallback() && h.SystemDNS != nil {
		if sysResp, sysUp := h.resolveServersForce(r, h.SystemDNS(), " (captive-fallback)", captiveTimeout); sysResp != nil {
			return sysResp, sysUp, true
		}
		h.captiveUntilNs.Store(0)
	}
	resp, up := h.forward(r)
	if hasAnswer(resp) || isServiceBindingNoData(r, resp) {
		return resp, up, false
	}
	sysResp, sysUp := h.resolveSystem(r)
	if hasAnswer(sysResp) {
		if resp == nil {
			// Public upstreams timed out while local DHCP DNS answered: likely a
			// captive portal firewalling external DNS. Avoid caching portal IPs.
			h.markCaptiveFallback()
			return sysResp, sysUp, true
		}
		return sysResp, sysUp, false
	}
	if resp == nil {
		return sysResp, sysUp, false
	}
	if resp.Rcode != mdns.RcodeSuccess && resp.Rcode != mdns.RcodeNameError && sysResp != nil {
		return sysResp, sysUp, false
	}
	return resp, up, false
}

// vpnLoopbackSystemResolvers returns any non-127.0.0.1 IPv4 loopback DNS
// servers currently reported by SystemDNS (e.g. 127.0.0.5:53 for a corporate
// WireGuard/CSE VPN DNS stub). Regular LAN/DHCP servers and 127.0.0.1/::1 are
// excluded so Remote DNS mode neither loops nor leaks NXDOMAINs to DHCP DNS.
func (h *Handler) vpnLoopbackSystemResolvers() []string {
	if h.SystemDNS == nil {
		return nil
	}
	var out []string
	for _, srv := range h.SystemDNS() {
		if isVPNLoopbackServer(srv) {
			out = append(out, srv)
		}
	}
	return out
}

func isVPNLoopbackServer(srv string) bool {
	s := strings.TrimSpace(srv)
	if s == "" || strings.Contains(s, "://") {
		return false
	}
	host := s
	if h, _, err := net.SplitHostPort(s); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil {
		return false
	}
	a := addr.Unmap().WithZone("")
	return a.Is4() && a.IsLoopback() && a != netip.AddrFrom4([4]byte{127, 0, 0, 1})
}

func (h *Handler) resolveSystem(r *mdns.Msg) (*mdns.Msg, string) {
	if h.SystemDNS == nil {
		return nil, ""
	}
	return h.resolveServers(r, h.SystemDNS(), " (system)", systemTimeout)
}

func (h *Handler) resolveServers(r *mdns.Msg, servers []string, tag string, timeout time.Duration) (*mdns.Msg, string) {
	return h.resolveServersOpts(r, servers, tag, timeout, false)
}

func (h *Handler) resolveServersForce(r *mdns.Msg, servers []string, tag string, timeout time.Duration) (*mdns.Msg, string) {
	return h.resolveServersOpts(r, servers, tag, timeout, true)
}

func (h *Handler) resolveServersOpts(r *mdns.Msg, servers []string, tag string, timeout time.Duration, ignoreBackoff bool) (*mdns.Msg, string) {
	active := make([]string, 0, len(servers))
	for _, up := range servers {
		if h.IsSelfAddr(up) || h.loopSkipped(up) {
			continue
		}
		if ignoreBackoff || !h.systemSkipped(up) {
			active = append(active, up)
		}
	}
	if len(active) == 0 {
		return nil, ""
	}
	if len(active) == 1 {
		resp := h.askTimeout(r.Copy(), active[0], timeout)
		if resp == nil {
			h.markSystemDown(active[0])
			return nil, ""
		}
		return resp, active[0] + tag
	}

	type result struct {
		resp *mdns.Msg
		up   string
	}
	ch := make(chan result, len(active))
	launch := func(up string) {
		req := r.Copy()
		go func() {
			resp := h.askTimeout(req, up, timeout)
			if resp == nil {
				h.markSystemDown(up)
			}
			ch <- result{resp, up}
		}()
	}

	next, pending := 1, 1
	launch(active[0])
	timer := time.NewTimer(systemHedgeDelay)
	defer timer.Stop()

	var fallback *mdns.Msg
	var fallbackUp string
	for pending > 0 {
		select {
		case res := <-ch:
			pending--
			if res.resp != nil {
				if hasAnswer(res.resp) {
					return res.resp, res.up + tag
				}
				if fallback == nil {
					fallback, fallbackUp = res.resp, res.up+tag
				}
				continue
			}
			// That server failed: try the next one straight away if we don't have a valid reply yet.
			if fallback == nil && next < len(active) {
				launch(active[next])
				next++
				pending++
			}
		case <-timer.C:
			if fallback == nil && next < len(active) {
				launch(active[next])
				next++
				pending++
				timer.Reset(systemHedgeDelay)
			}
		}
	}
	return fallback, fallbackUp
}

// GetUpstreams returns a copy of the configured custom upstreams in priority order.
func (h *Handler) GetUpstreams() []string {
	h.rttMu.RLock()
	defer h.rttMu.RUnlock()
	return append([]string(nil), h.Upstreams...)
}

// SetUpstreams replaces the configured custom upstreams at runtime in exact priority order.
func (h *Handler) SetUpstreams(ups []string) {
	h.rttMu.Lock()
	h.Upstreams = append([]string(nil), ups...)
	h.rttMu.Unlock()
	keep := make(map[string]bool, len(ups))
	for _, u := range ups {
		keep[u] = true
	}
	h.rttMap.Range(func(k, _ any) bool {
		if u, ok := k.(string); ok && !keep[u] {
			h.rttMap.Delete(u)
		}
		return true
	})
}

// GetSystemDNS returns the currently detected OS system resolvers (read-only fallback).
func (h *Handler) GetSystemDNS() []string {
	if h.SystemDNS == nil {
		return nil
	}
	return append([]string(nil), h.SystemDNS()...)
}

// GetRemoteDNS returns the configured remote Blocker DNS target ("ip:port"), or "" if local filtering is active.
func (h *Handler) GetRemoteDNS() string {
	if p := h.remoteDNS.Load(); p != nil {
		return *p
	}
	return ""
}

// SetRemoteDNS configures a remote Blocker DNS server to forward queries to (or "" to resume local filtering).
func (h *Handler) SetRemoteDNS(addr string) {
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		h.remoteDNS.Store(nil)
	} else {
		h.remoteDNS.Store(&trimmed)
	}
	h.remoteDownNs.Store(0)
}

func (h *Handler) remoteSkipped() bool {
	until := h.remoteDownNs.Load()
	return until > 0 && time.Now().UnixNano() < until
}

func (h *Handler) markRemoteDown() {
	h.remoteDownNs.Store(time.Now().Add(remoteBackoff).UnixNano())
}

// IsSelfAddr reports whether addr points back to this BlockerD server itself.
func (h *Handler) IsSelfAddr(addr string) bool {
	return h != nil && h.IsSelfUpstream != nil && h.IsSelfUpstream(addr)
}

// ClearSystemDown resets the failure backoff for system and per-domain resolvers
// (e.g. when a VPN connects, Wi-Fi switches, or /etc/resolver/* changes).
func (h *Handler) ClearSystemDown() {
	h.rttMu.Lock()
	clear(h.sysDown)
	clear(h.loopDown)
	h.rttMu.Unlock()
	h.captiveUntilNs.Store(0)
	h.remoteDownNs.Store(0)
}

func (h *Handler) systemSkipped(up string) bool {
	h.rttMu.RLock()
	defer h.rttMu.RUnlock()
	return time.Now().Before(h.sysDown[up])
}

func (h *Handler) markSystemDown(up string) {
	h.rttMu.Lock()
	defer h.rttMu.Unlock()
	if h.sysDown == nil {
		h.sysDown = map[string]time.Time{}
	}
	h.sysDown[up] = time.Now().Add(systemBackoff)
}

func (h *Handler) loopSkipped(up string) bool {
	h.rttMu.RLock()
	defer h.rttMu.RUnlock()
	return time.Now().Before(h.loopDown[up])
}

func (h *Handler) markLoopDown(up, domain, client string) {
	now := time.Now()
	h.rttMu.Lock()
	if h.loopDown == nil {
		h.loopDown = map[string]time.Time{}
	}
	h.loopDown[up] = now.Add(loopBackoff)
	h.rttMu.Unlock()

	h.loopWarnMu.Lock()
	if h.loopWarned == nil {
		h.loopWarned = map[string]time.Time{}
	}
	shouldLog := now.After(h.loopWarned[up])
	if shouldLog {
		h.loopWarned[up] = now.Add(30 * time.Second)
	}
	h.loopWarnMu.Unlock()
	if shouldLog {
		log.Printf("dns forwarding loop detected for %s via %s (bounced from %s); suppressing resolver for %v", domain, up, client, loopBackoff)
	}
}

func questionKey(r *mdns.Msg) string {
	if r == nil || len(r.Question) == 0 {
		return ""
	}
	q := r.Question[0]
	name := strings.TrimSuffix(strings.ToLower(q.Name), ".")
	return name + "|" + strconv.Itoa(int(q.Qtype)) + "|" + strconv.Itoa(int(q.Qclass))
}

func upstreamHostIP(up string) string {
	if IsDoHUpstream(up) {
		return ""
	}
	host, _, err := net.SplitHostPort(up)
	if err != nil {
		host = strings.Trim(up, "[]")
	}
	if addr, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return addr.Unmap().WithZone("").String()
	}
	return ""
}

func (h *Handler) trackOutbound(key, up string) func() {
	if key == "" || upstreamHostIP(up) == "" {
		return func() {}
	}
	h.outboundMu.Lock()
	if h.outboundCalls == nil {
		h.outboundCalls = map[string]map[string]int{}
	}
	m := h.outboundCalls[key]
	if m == nil {
		m = map[string]int{}
		h.outboundCalls[key] = m
	}
	m[up]++
	h.outboundActive.Add(1)
	h.outboundMu.Unlock()

	return func() {
		h.outboundMu.Lock()
		if m := h.outboundCalls[key]; m != nil {
			if m[up] <= 1 {
				delete(m, up)
			} else {
				m[up]--
			}
			if len(m) == 0 {
				delete(h.outboundCalls, key)
			}
		}
		h.outboundActive.Add(-1)
		h.outboundMu.Unlock()
	}
}

func (h *Handler) detectOutboundLoop(key, client string) string {
	if key == "" || client == "" {
		return ""
	}
	clientNorm := client
	if addr, err := netip.ParseAddr(strings.Trim(client, "[]")); err == nil {
		clientNorm = addr.Unmap().WithZone("").String()
	}
	h.outboundMu.Lock()
	defer h.outboundMu.Unlock()
	m := h.outboundCalls[key]
	if len(m) == 0 {
		return ""
	}
	for up := range m {
		upHost := upstreamHostIP(up)
		if upHost != "" && upHost == clientNorm {
			return up
		}
	}
	return ""
}

// forward asks configured custom upstreams in their configured priority order.
// The primary upstream is always tried first; if it fails immediately, the next
// upstream is tried right away. If it stalls past the failover hedge delay, the
// next upstream in priority order is launched so a dead resolver never blocks queries.
func (h *Handler) forward(r *mdns.Msg) (*mdns.Msg, string) {
	ups, hedge := h.order()
	if len(ups) == 0 {
		return nil, ""
	}
	type result struct {
		resp *mdns.Msg
		up   string
	}
	ch := make(chan result, len(ups))
	launch := func(up string) {
		req := r.Copy()
		go func() { ch <- result{h.ask(req, up), up} }()
	}
	next, pending := 1, 1
	launch(ups[0])
	timer := time.NewTimer(hedge)
	defer timer.Stop()
	for pending > 0 {
		select {
		case res := <-ch:
			pending--
			if res.resp != nil {
				return res.resp, res.up
			}
			if next < len(ups) { // that one failed: try the next straight away
				launch(ups[next])
				next++
				pending++
			}
		case <-timer.C:
			if next < len(ups) {
				launch(ups[next])
				next++
				pending++
				timer.Reset(hedge)
			}
		}
	}
	return nil, ""
}

// ask queries one upstream and records its response time. Plain upstreams ("ip:port")
// use UDP, retrying over TCP if truncated; "http://"/"https://" upstreams use DNS-over-HTTPS.
func (h *Handler) ask(r *mdns.Msg, up string) *mdns.Msg {
	return h.askTimeout(r, up, 2*time.Second)
}

func (h *Handler) askTimeout(r *mdns.Msg, up string, timeout time.Duration) *mdns.Msg {
	if h.IsSelfAddr(up) || h.loopSkipped(up) {
		return nil
	}
	stop := h.trackOutbound(questionKey(r), up)
	defer stop()

	start := time.Now()
	var resp *mdns.Msg
	var err error
	if IsDoHUpstream(up) {
		resp, err = h.askDoH(r, up)
	} else {
		resp, err = h.udpPool.exchange(r, up, timeout)
		if err == nil && resp != nil && resp.Truncated {
			if tcpConn, derr := dialDNSConn("tcp", up, timeout); derr == nil {
				c := &mdns.Client{Net: "tcp", Timeout: timeout}
				resp, _, err = c.ExchangeWithConn(r, tcpConn)
				_ = tcpConn.Close()
			} else {
				err = derr
			}
		}
	}
	if err != nil || resp == nil || resp.Rcode == mdns.RcodeServerFailure {
		return nil
	}
	h.noteRTT(up, time.Since(start))
	return resp
}

// ResolveExternal resolves an external target name (e.g. a local CNAME pointing
// to a public host) through the handler's normal upstream resolution pipeline.
func (h *Handler) ResolveExternal(name string, qtype uint16) ([]mdns.RR, error) {
	req := new(mdns.Msg)
	req.SetQuestion(mdns.Fqdn(name), qtype)
	req.RecursionDesired = true
	resp, _ := h.resolve(req)
	if resp == nil {
		return nil, errors.New("upstream resolution failed")
	}
	return resp.Answer, nil
}

// ForwardGuarded exchanges a DNS query with upstream while enforcing BlockerD's
// self-address exclusion and 1-hop/2-hop forwarding-loop detection.
func (h *Handler) ForwardGuarded(r *mdns.Msg, up string, timeout time.Duration) (*mdns.Msg, error) {
	if h.IsSelfAddr(up) {
		return nil, errors.New("upstream points to self")
	}
	if h.loopSkipped(up) {
		return nil, errors.New("upstream suppressed due to forwarding loop")
	}
	stop := h.trackOutbound(questionKey(r), up)
	defer stop()

	resp, err := h.udpPool.exchange(r.Copy(), up, timeout)
	if err == nil && resp != nil && resp.Truncated {
		c := &mdns.Client{Net: "tcp", Timeout: timeout}
		resp, _, err = c.Exchange(r.Copy(), up)
	}
	return resp, err
}

// askRemote forwards a query to a remote Blocker server, preserving its exact
// DNS response (including SERVFAIL for genuinely broken upstream domains) and
// returning an error only on transport/network failure.
func (h *Handler) askRemote(r *mdns.Msg, remote string, timeout time.Duration) (*mdns.Msg, error) {
	if h.IsSelfAddr(remote) {
		return nil, errors.New("remote_dns points to self")
	}
	stop := h.trackOutbound(questionKey(r), remote)
	defer stop()

	start := time.Now()
	var resp *mdns.Msg
	var err error
	if IsDoHUpstream(remote) {
		resp, err = h.askDoH(r, remote)
	} else {
		resp, err = h.udpPool.exchange(r, remote, timeout)
		if err == nil && resp != nil && resp.Truncated {
			c := &mdns.Client{Net: "tcp", Timeout: timeout}
			resp, _, err = c.Exchange(r, remote)
		}
	}
	if err != nil || resp == nil {
		return nil, err
	}
	h.noteRTT(remote, time.Since(start))
	return resp, nil
}

func (h *Handler) noteRTT(up string, d time.Duration) {
	v, ok := h.rttMap.Load(up)
	if !ok {
		a := &atomic.Int64{}
		a.Store(d.Nanoseconds())
		actual, loaded := h.rttMap.LoadOrStore(up, a)
		if !loaded {
			return
		}
		v = actual
	}
	a := v.(*atomic.Int64)
	ns := d.Nanoseconds()
	for {
		old := a.Load()
		next := ns
		if old > 0 {
			next = (old*7 + ns*3) / 10
		}
		if a.CompareAndSwap(old, next) {
			return
		}
	}
}

func (h *Handler) getRTT(up string) time.Duration {
	if v, ok := h.rttMap.Load(up); ok {
		return time.Duration(v.(*atomic.Int64).Load())
	}
	return 0
}

// order returns configured upstreams in their exact priority order and a failover
// hedge delay (at least 250 ms, up to 500 ms) so the primary upstream wins whenever
// healthy while a silently-dropping upstream still fails over cleanly in order.
func (h *Handler) order() ([]string, time.Duration) {
	h.rttMu.RLock()
	ups := append([]string(nil), h.Upstreams...)
	h.rttMu.RUnlock()
	if len(ups) == 0 {
		return nil, 0
	}
	base := h.getRTT(ups[0])
	if base <= 0 {
		base = 125 * time.Millisecond
	}
	hedge := 2 * base
	if hedge < 250*time.Millisecond {
		hedge = 250 * time.Millisecond
	}
	if hedge > 500*time.Millisecond {
		hedge = 500 * time.Millisecond
	}
	return ups, hedge
}

// sinkhole answers A/AAAA with 0.0.0.0/:: and everything else with empty NOERROR.
func sinkhole(r *mdns.Msg, q mdns.Question) *mdns.Msg {
	m := new(mdns.Msg)
	m.SetReply(r)
	hdr := mdns.RR_Header{Name: q.Name, Class: mdns.ClassINET, Ttl: 60}
	switch q.Qtype {
	case mdns.TypeA:
		hdr.Rrtype = mdns.TypeA
		m.Answer = []mdns.RR{&mdns.A{Hdr: hdr, A: net.IPv4zero}}
	case mdns.TypeAAAA:
		hdr.Rrtype = mdns.TypeAAAA
		m.Answer = []mdns.RR{&mdns.AAAA{Hdr: hdr, AAAA: net.IPv6zero}}
	}
	return m
}

func reply(w mdns.ResponseWriter, r, m *mdns.Msg) {
	if _, isUDP := w.RemoteAddr().(*net.UDPAddr); isUDP {
		size := 512
		if opt := r.IsEdns0(); opt != nil {
			size = int(opt.UDPSize())
		}
		m.Truncate(size)
	}
	_ = w.WriteMsg(m)
}

func clientIP(w mdns.ResponseWriter) string {
	if ip := model.NormIP(w.RemoteAddr().String()); ip != "" {
		return ip
	}
	return w.RemoteAddr().String()
}
