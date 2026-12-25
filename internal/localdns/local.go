// Package localdns answers the names a public resolver cannot: admin-defined
// local records, LAN names (via conditional forwarding to the router), and
// *.local (via multicast DNS).
package localdns

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

// Settings is the small key/value store the daemon already has (store.Setting / SetSetting).
type Settings interface {
	Setting(key string) (string, error)
	SetSetting(key, value string) error
}

const settingsKey = "local_dns"

// Kind says how a query was answered, for the query log.
type Kind string

const (
	KindRecord  Kind = "local-record"
	KindBuiltin Kind = "builtin"
	KindMDNS    Kind = "mdns"
	KindForward Kind = "local-forward"
	KindNoName  Kind = "local-nxdomain"
)

type stored struct {
	Version int      `json:"version"`
	Config  Config   `json:"config"`
	Records []Record `json:"records"`
}

// Resolver resolves an outside name for a local CNAME (typically your normal upstream path).
type Resolver func(name string, qtype uint16) ([]dns.RR, error)

// Forwarder exchanges a conditionally-forwarded DNS query with upstream.
type Forwarder func(req *dns.Msg, upstream string, timeout time.Duration) (*dns.Msg, error)

type Local struct {
	// ForwardTimeout and MDNSTimeout default to 2s and 1s. Set them before serving.
	ForwardTimeout time.Duration
	MDNSTimeout    time.Duration

	table *Table
	store Settings
	self  []string

	mu        sync.RWMutex
	cfg       Config
	resolve   Resolver
	isSelf    func(string) bool
	onChange  func()
	forwarder Forwarder
	// saveMu serializes read-modify-write cycles of the stored document.
	saveMu sync.Mutex
}

// New loads the saved records and settings. self lists this resolver's own
// listen addresses (used to refuse an Upstream that would loop). The returned
// *Local is always usable: if the saved data is damaged, err says so and the
// defaults and empty table are used.
func New(store Settings, self ...string) (*Local, error) {
	l := &Local{table: NewTable(), store: store, self: self, cfg: DefaultConfig()}
	raw, err := store.Setting(settingsKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return l, err
	}
	var s stored
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return l, invalidf("saved local DNS data is damaged: %v", err)
	}
	if cfg, err := s.Config.normalize(self); err == nil {
		l.cfg = cfg
	}
	if skipped := l.table.Replace(s.Records); skipped > 0 {
		return l, invalidf("%d saved local DNS records were invalid and skipped", skipped)
	}
	return l, nil
}

func (l *Local) Config() Config {
	l.mu.RLock()
	defer l.mu.RUnlock()
	c := l.cfg
	c.Domains = append([]string{}, c.Domains...)
	rules := make([]ForwardRule, 0, len(c.Rules))
	for _, r := range c.Rules {
		rules = append(rules, r.clone())
	}
	c.Rules = rules
	return c
}

// HasRule reports whether an explicit, enabled conditional forwarding rule
// covers rawName. Such rules take priority over OS per-domain resolvers.
func (l *Local) HasRule(rawName string) bool {
	if l == nil {
		return false
	}
	name := normName(rawName)
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.cfg.hasRule(name)
}

func (l *Local) Records() []Record { return l.table.List() }

// ReverseIP returns the first static Local DNS hostname pointing to ip, or "".
func (l *Local) ReverseIP(ip string) string {
	if l == nil {
		return ""
	}
	arpa, err := dns.ReverseAddr(strings.TrimSpace(ip))
	if err != nil {
		return ""
	}
	if names := l.table.Reverse(normName(arpa)); len(names) > 0 {
		return names[0]
	}
	return ""
}

// Inspection describes how Local DNS would handle a given domain without performing
// network I/O or mutating state.
type Inspection struct {
	Matched  bool     `json:"matched"`
	Kind     Kind     `json:"kind,omitempty"`
	Detail   string   `json:"detail,omitempty"`
	Records  []Record `json:"records,omitempty"`
	PTRNames []string `json:"ptr_names,omitempty"`
	Upstream string   `json:"upstream,omitempty"`
	Rule     string   `json:"rule,omitempty"`
	Dynamic  bool     `json:"dynamic,omitempty"` // true for mDNS / conditional forward / single-label (runs after blocklist)
}

func routeDetail(rt Route) string {
	servers := strings.Join(rt.Servers, ", ")
	if rt.RuleID == "" {
		return "Conditionally forwarded to LAN upstream " + servers
	}
	name := rt.RuleName
	if name == "" {
		name = rt.Zone
	}
	return fmt.Sprintf("Conditionally forwarded by rule %q (zone %s) to %s", name, rt.Zone, servers)
}

// Inspect reports whether name matches a static local record (evaluated before
// blocklists) or a dynamic LAN rule (evaluated after blocklists).
func (l *Local) Inspect(rawName string, qtype uint16) Inspection {
	name := normName(rawName)
	if name == "" {
		return Inspection{}
	}
	if recs := l.table.MatchRecords(name); len(recs) > 0 {
		return Inspection{
			Matched: true,
			Kind:    KindRecord,
			Detail:  "Matched custom Local DNS record (takes priority over blocklists)",
			Records: recs,
		}
	}
	if qtype == dns.TypePTR {
		if ptrs := l.table.Reverse(name); len(ptrs) > 0 {
			return Inspection{
				Matched:  true,
				Kind:     KindRecord,
				Detail:   "Matched automatic reverse PTR for custom Local DNS record",
				PTRNames: ptrs,
			}
		}
	}
	if name == "localhost" || strings.HasSuffix(name, ".localhost") {
		return Inspection{
			Matched: true,
			Kind:    KindBuiltin,
			Detail:  "Built-in RFC 6761 localhost record (127.0.0.1 / ::1)",
		}
	}
	cfg := l.Config()
	if cfg.MDNS && strings.HasSuffix(name, ".local") {
		return Inspection{
			Matched: true,
			Kind:    KindMDNS,
			Detail:  "Resolved on LAN via multicast DNS (*.local)",
			Dynamic: true,
		}
	}
	if rt, ok := cfg.route(name); ok {
		return Inspection{
			Matched:  true,
			Kind:     KindForward,
			Detail:   routeDetail(rt),
			Upstream: strings.Join(rt.Servers, ", "),
			Rule:     rt.RuleName,
			Dynamic:  true,
		}
	}
	if cfg.SingleLabel && cfg.Upstream == "" && !strings.Contains(name, ".") {
		return Inspection{
			Matched: true,
			Kind:    KindNoName,
			Detail:  "Single-label hostname kept local (NXDOMAIN — never leaked to public DNS)",
			Dynamic: true,
		}
	}
	return Inspection{}
}

// SetResolver is optional. When a local CNAME points at an outside name, r is
// called to resolve it and its answer is appended. Safe to call while serving.
func (l *Local) SetResolver(r Resolver) {
	l.mu.Lock()
	l.resolve = r
	l.mu.Unlock()
}

// SetIsSelf registers an optional predicate rejecting upstream addresses that
// point back to this BlockerD server itself (including local LAN interface IPs).
func (l *Local) SetIsSelf(fn func(string) bool) {
	l.mu.Lock()
	l.isSelf = fn
	l.mu.Unlock()
}

// SetOnChange registers an optional callback invoked whenever records or config
// change (e.g. to flush the DNS cache).
func (l *Local) SetOnChange(fn func()) {
	l.mu.Lock()
	l.onChange = fn
	l.mu.Unlock()
}

// SetForwarder registers an optional custom upstream forwarder (e.g. wrapped
// with DNS forwarding-loop detection).
func (l *Local) SetForwarder(fn Forwarder) {
	l.mu.Lock()
	l.forwarder = fn
	l.mu.Unlock()
}

func (l *Local) notifyChange() {
	l.mu.RLock()
	fn := l.onChange
	l.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

// Reload re-reads saved local DNS records and config from the underlying store
// (e.g. after an HA replica sync).
func (l *Local) Reload() error {
	l.saveMu.Lock()
	defer l.saveMu.Unlock()
	raw, err := l.store.Setting(settingsKey)
	if err != nil {
		return err
	}
	if strings.TrimSpace(raw) == "" {
		l.mu.Lock()
		l.cfg = DefaultConfig()
		l.mu.Unlock()
		l.table.Replace(nil)
		l.notifyChange()
		return nil
	}
	var s stored
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return invalidf("saved local DNS data is damaged: %v", err)
	}
	if cfg, err := s.Config.normalize(l.self); err == nil {
		l.mu.Lock()
		l.cfg = cfg
		l.mu.Unlock()
	}
	l.table.Replace(s.Records)
	l.notifyChange()
	return nil
}

func (l *Local) resolver() Resolver {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.resolve
}

func (l *Local) persist() error {
	s := stored{Version: 1, Config: l.Config(), Records: l.table.List()}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return l.store.SetSetting(settingsKey, string(b))
}

// SetConfig validates, applies and saves new settings.
func (l *Local) SetConfig(c Config) error {
	c, err := c.normalize(l.self)
	if err != nil {
		return err
	}
	l.mu.RLock()
	isSelf := l.isSelf
	l.mu.RUnlock()
	if c.Upstream != "" && isSelf != nil && isSelf(c.Upstream) {
		return invalidf("upstream %s is this resolver itself, which would loop", c.Upstream)
	}
	if isSelf != nil {
		for _, r := range c.Rules {
			for _, s := range r.Servers {
				if isSelf(s) {
					return invalidf("rule %q: server %s is this resolver itself, which would loop", r.Name, s)
				}
			}
		}
	}
	l.saveMu.Lock()
	defer l.saveMu.Unlock()
	l.mu.Lock()
	old := l.cfg
	l.cfg = c
	l.mu.Unlock()
	if err := l.persist(); err != nil {
		l.mu.Lock()
		l.cfg = old
		l.mu.Unlock()
		return err
	}
	l.notifyChange()
	return nil
}

// AddRecord validates, applies and saves a record.
func (l *Local) AddRecord(r Record) (Record, error) {
	l.saveMu.Lock()
	defer l.saveMu.Unlock()
	added, err := l.table.Add(r)
	if err != nil {
		return added, err
	}
	if err := l.persist(); err != nil {
		l.table.Delete(added.ID)
		return Record{}, err
	}
	l.notifyChange()
	return added, nil
}

// DeleteRecord removes a record by ID.
func (l *Local) DeleteRecord(id string) error {
	l.saveMu.Lock()
	defer l.saveMu.Unlock()
	var removed Record
	for _, r := range l.table.List() {
		if r.ID == id {
			removed = r
		}
	}
	if !l.table.Delete(id) {
		return &Error{ErrNotFound, "no such record"}
	}
	if err := l.persist(); err != nil {
		_, _ = l.table.add(removed, removed.ID) // roll back
		return err
	}
	l.notifyChange()
	return nil
}

func (l *Local) forwardTimeout() time.Duration {
	if l.ForwardTimeout > 0 {
		return l.ForwardTimeout
	}
	return 2 * time.Second
}

func (l *Local) mdnsTimeout() time.Duration {
	if l.MDNSTimeout > 0 {
		return l.MDNSTimeout
	}
	return time.Second
}

// Serve answers req if it is a local question and reports how. When it returns
// false nothing was written, and the caller continues with its normal pipeline
// (blocklist, cache, public upstream).
//
// Order: admin records, built-in localhost, *.local (mDNS), conditional forwarding.
func (l *Local) Serve(w dns.ResponseWriter, req *dns.Msg) (Kind, bool) {
	if kind, _, ok := l.ServeRecordMsg(w, req); ok {
		return kind, true
	}
	kind, _, ok := l.ServeDynamicMsg(w, req, true)
	return kind, ok
}

// ServeRecordMsg answers admin-defined local DNS records (A, AAAA, CNAME,
// wildcards, automatic reverse PTR) and built-in RFC 6761 localhost.
func (l *Local) ServeRecordMsg(w dns.ResponseWriter, req *dns.Msg) (Kind, *dns.Msg, bool) {
	if req.Opcode != dns.OpcodeQuery || len(req.Question) != 1 || req.Question[0].Qclass != dns.ClassINET {
		return "", nil, false
	}
	q := req.Question[0]
	name := normName(q.Name)

	// 1. records the admin defined
	if rrs, tail, exists := l.table.Lookup(name, q.Qtype); exists {
		if res := l.resolver(); tail != "" && res != nil && (q.Qtype == dns.TypeA || q.Qtype == dns.TypeAAAA) {
			if ext, err := res(tail, q.Qtype); err == nil {
				rrs = append(rrs, ext...)
			}
		}
		m := l.reply(w, req, dns.RcodeSuccess, rrs, true)
		return KindRecord, m, true
	}
	if q.Qtype == dns.TypePTR {
		if names := l.table.Reverse(name); len(names) > 0 {
			var rrs []dns.RR
			for _, n := range names {
				rrs = append(rrs, &dns.PTR{
					Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypePTR, Class: dns.ClassINET, Ttl: defaultTTL},
					Ptr: dns.Fqdn(n),
				})
			}
			m := l.reply(w, req, dns.RcodeSuccess, rrs, true)
			return KindRecord, m, true
		}
	}

	// 2. localhost, RFC 6761
	if name == "localhost" || strings.HasSuffix(name, ".localhost") {
		var rrs []dns.RR
		h := dns.RR_Header{Name: q.Name, Class: dns.ClassINET, Ttl: defaultTTL}
		switch q.Qtype {
		case dns.TypeA:
			h.Rrtype = dns.TypeA
			rrs = append(rrs, &dns.A{Hdr: h, A: net.IPv4(127, 0, 0, 1).To4()})
		case dns.TypeAAAA:
			h.Rrtype = dns.TypeAAAA
			rrs = append(rrs, &dns.AAAA{Hdr: h, AAAA: net.IPv6loopback})
		}
		m := l.reply(w, req, dns.RcodeSuccess, rrs, true)
		return KindBuiltin, m, true
	}

	return "", nil, false
}

// ServeDynamicMsg answers *.local (mDNS), LAN conditional forwarding, and
// (when blockSingleLabel is true and no upstream is configured) single-label
// NXDOMAIN protection so bare hostnames don't leak to public DNS.
func (l *Local) ServeDynamicMsg(w dns.ResponseWriter, req *dns.Msg, blockSingleLabel bool) (Kind, *dns.Msg, bool) {
	if req.Opcode != dns.OpcodeQuery || len(req.Question) != 1 || req.Question[0].Qclass != dns.ClassINET {
		return "", nil, false
	}
	q := req.Question[0]
	name := normName(q.Name)
	cfg := l.Config()

	// 3. *.local belongs to multicast DNS
	if cfg.MDNS && strings.HasSuffix(name, ".local") {
		if q.Qtype != dns.TypeA && q.Qtype != dns.TypeAAAA {
			m := l.reply(w, req, dns.RcodeSuccess, nil, false) // HTTPS/SVCB/TXT...: do not wait for a timeout
			return KindMDNS, m, true
		}
		res := mdnsLookup(context.Background(), name, q.Qtype, l.mdnsTimeout())
		if len(res.rrs) > 0 || res.nodata {
			m := l.reply(w, req, dns.RcodeSuccess, res.rrs, false)
			return KindMDNS, m, true
		}
		if _, ok := cfg.route(name); !ok { // "local" is not one of the forwarded zones
			m := l.reply(w, req, dns.RcodeNameError, nil, false)
			return KindNoName, m, true
		}
	}

	// 4. LAN / corporate / homelab zones go to their configured servers instead of the public resolvers
	if rt, ok := cfg.route(name); ok {
		m, ok := l.forward(w, req, rt.Servers)
		return KindForward, m, ok
	}
	if blockSingleLabel && cfg.SingleLabel && cfg.Upstream == "" && name != "" && !strings.Contains(name, ".") {
		m := l.reply(w, req, dns.RcodeNameError, nil, false) // never leak "nas" to public DNS
		return KindNoName, m, true
	}
	return "", nil, false
}

func (l *Local) forward(w dns.ResponseWriter, req *dns.Msg, servers []string) (*dns.Msg, bool) {
	resp, _, err := l.exchangeAny(req, servers)
	if err != nil || resp == nil {
		m := l.reply(w, req, dns.RcodeServerFailure, nil, false)
		return m, true
	}
	resp.Id = req.Id
	fit(w, req, resp)
	_ = w.WriteMsg(resp)
	return resp, true
}

// exchangeAny asks servers in order, failing over to the next one when a
// server errors or returns SERVFAIL/REFUSED. It returns the answering server.
func (l *Local) exchangeAny(req *dns.Msg, servers []string) (*dns.Msg, string, error) {
	l.mu.RLock()
	fn := l.forwarder
	l.mu.RUnlock()
	if fn == nil {
		fn = exchange
	}
	timeout := l.forwardTimeout()
	if len(servers) > 1 {
		// Keep total worst-case latency bounded while still allowing failover.
		timeout = max(timeout/time.Duration(len(servers)), 700*time.Millisecond)
	}
	var lastErr error
	var fallback *dns.Msg
	var fallbackSrv string
	for _, s := range servers {
		resp, err := fn(req, s, timeout)
		if err != nil || resp == nil {
			if err == nil {
				err = fmt.Errorf("no response from %s", s)
			}
			lastErr = err
			continue
		}
		if resp.Rcode == dns.RcodeServerFailure || resp.Rcode == dns.RcodeRefused {
			if fallback == nil {
				fallback, fallbackSrv = resp, s
			}
			continue
		}
		return resp, s, nil
	}
	if fallback != nil {
		return fallback, fallbackSrv, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no DNS servers configured")
	}
	return nil, "", lastErr
}

// TestResult is the outcome of a live conditional forwarding test query.
type TestResult struct {
	Name      string   `json:"name"`
	Type      string   `json:"type"`
	Matched   bool     `json:"matched"`
	Rule      string   `json:"rule,omitempty"`
	RuleID    string   `json:"rule_id,omitempty"`
	Zone      string   `json:"zone,omitempty"`
	Servers   []string `json:"servers,omitempty"`
	Server    string   `json:"server,omitempty"`
	Rcode     string   `json:"rcode,omitempty"`
	Answers   []string `json:"answers,omitempty"`
	LatencyMs float64  `json:"latency_ms"`
	Error     string   `json:"error,omitempty"`
}

// Test resolves rawName through conditional forwarding (bypassing cache and
// blocklists) and reports which rule and server answered.
func (l *Local) Test(rawName string, qtype uint16) TestResult {
	name := normName(rawName)
	res := TestResult{Name: name, Type: dns.TypeToString[qtype]}
	if name == "" {
		res.Error = "enter a domain name or IP address"
		return res
	}
	rt, ok := l.Config().route(name)
	if !ok {
		res.Error = "no conditional forwarding rule matches this name; it would use your normal upstream resolvers"
		return res
	}
	res.Matched, res.Rule, res.RuleID, res.Zone, res.Servers = true, rt.RuleName, rt.RuleID, rt.Zone, rt.Servers
	req := new(dns.Msg)
	req.SetQuestion(dns.Fqdn(name), qtype)
	req.RecursionDesired = true
	start := time.Now()
	resp, srv, err := l.exchangeAny(req, rt.Servers)
	res.LatencyMs = float64(time.Since(start).Microseconds()) / 1000
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.Server = srv
	res.Rcode = dns.RcodeToString[resp.Rcode]
	for _, rr := range resp.Answer {
		parts := strings.SplitN(rr.String(), "\t", 5)
		val := rr.String()
		if len(parts) == 5 {
			val = parts[3] + " " + parts[4]
		}
		res.Answers = append(res.Answers, val)
	}
	return res
}

// exchange asks upstream over UDP and retries over TCP if the answer was truncated.
func exchange(req *dns.Msg, upstream string, timeout time.Duration) (*dns.Msg, error) {
	c := &dns.Client{Net: "udp", Timeout: timeout}
	resp, _, err := c.Exchange(req.Copy(), upstream)
	if err == nil && resp.Truncated {
		c.Net = "tcp"
		resp, _, err = c.Exchange(req.Copy(), upstream)
	}
	return resp, err
}

func (l *Local) reply(w dns.ResponseWriter, req *dns.Msg, rcode int, rrs []dns.RR, authoritative bool) *dns.Msg {
	m := new(dns.Msg)
	m.SetReply(req)
	m.Authoritative = authoritative
	m.RecursionAvailable = true
	m.Rcode = rcode
	m.Answer = rrs
	if o := req.IsEdns0(); o != nil {
		m.SetEdns0(o.UDPSize(), false)
	}
	fit(w, req, m)
	_ = w.WriteMsg(m)
	return m
}

// fit truncates a UDP answer to what the client can accept.
func fit(w dns.ResponseWriter, req, resp *dns.Msg) {
	if _, ok := w.RemoteAddr().(*net.UDPAddr); !ok {
		return
	}
	size := dns.MinMsgSize
	if o := req.IsEdns0(); o != nil && int(o.UDPSize()) > size {
		size = int(o.UDPSize())
	}
	resp.Truncate(size)
}
