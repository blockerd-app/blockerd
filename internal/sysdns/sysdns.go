// Package sysdns points the operating system's DNS settings at the local
// resolver and restores the user's original settings afterwards. Requires
// root (macOS, Linux) or Administrator / SYSTEM (Windows).
//
// This file is platform independent. Each OS provides five primitives in
// sysdns_<os>.go: services, current, set, flush and PrimaryService.
package sysdns

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/blockerd-app/blockerd/internal/model"
)

const local = "127.0.0.1"

// Backup maps network service -> original DNS servers (empty = automatic/DHCP).
type Backup map[string][]string

// mu serializes everything that reads or writes the backup file or changes DNS.
// Apply runs from a ticker and from the API handler at the same time.
var mu sync.Mutex

func backupPath(dir string) string { return filepath.Join(dir, "dns-backup.json") }

func load(dir string) Backup {
	b := Backup{}
	if data, err := os.ReadFile(backupPath(dir)); err == nil {
		_ = json.Unmarshal(data, &b)
	}
	return b
}

func save(dir string, b Backup) error {
	data, _ := json.MarshalIndent(b, "", "  ")
	return os.WriteFile(backupPath(dir), data, 0o600)
}

// osLayer is everything the logic below needs from the operating system.
// Tests replace plat with an in-memory fake.
type osLayer struct {
	services  func() ([]string, error)
	current   func(svc string) ([]string, error)
	set       func(svc string, servers []string) error
	flush     func()
	primary   func() (string, error)
	enablePF  func(port int, lanIf string) error
	disablePF func() error
}

var plat = osLayer{
	services: services, current: current, set: set, flush: flush,
	primary: PrimaryService, enablePF: EnablePF, disablePF: DisablePF,
}

// HasBackup reports whether Apply changed this machine's DNS and Restore has not run since.
func HasBackup(dir string) bool {
	mu.Lock()
	defer mu.Unlock()
	_, err := os.Stat(backupPath(dir))
	return err == nil
}

var (
	getSystemUpstreamDNS = GetSystemUpstreamDNS
	listInterfaceAddrs   = net.InterfaceAddrs
)

// SelfMatcher reports whether a "host:port" DNS upstream address points back to
// this blockerd process (its explicit listen address, 127.0.0.1/::1 on a listen
// or intercepted port, or any local interface IP when listening on a wildcard
// address such as ":53" or "0.0.0.0:53").
type SelfMatcher struct {
	exAddrs       map[string]bool
	exPorts       map[string]bool
	wildcardPorts map[string]bool

	mu      sync.Mutex
	ips     map[netip.Addr]bool
	fetched time.Time
}

// NewSelfMatcher constructs a SelfMatcher from blockerd's listen addresses
// (e.g. ":53", "10.0.2.140:53", "127.0.0.1:5300").
func NewSelfMatcher(exclude []string) *SelfMatcher {
	exAddrs, exPorts, wildcardPorts := parseExcludes(exclude)
	return &SelfMatcher{
		exAddrs:       exAddrs,
		exPorts:       exPorts,
		wildcardPorts: wildcardPorts,
	}
}

// IsSelf reports whether hostPort ("ip:port" or bare IP) points back to this
// blockerd instance.
func (m *SelfMatcher) IsSelf(hostPort string) bool {
	if m == nil {
		return false
	}
	s := strings.TrimSpace(hostPort)
	if s == "" || strings.Contains(s, "://") {
		return false
	}
	host, port := s, "53"
	if ip := net.ParseIP(strings.Trim(s, "[]")); ip != nil {
		host = ip.String()
	} else if h, p, err := net.SplitHostPort(s); err == nil {
		host, port = h, p
	} else {
		return false
	}
	addr, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil {
		return false
	}
	a := addr.Unmap().WithZone("")
	if m.exAddrs[net.JoinHostPort(a.String(), port)] {
		return true
	}
	if (isSelfLoopback(a) || a.IsUnspecified()) && m.exPorts[port] {
		return true
	}
	if m.wildcardPorts[port] && m.isLocalIP(a) {
		return true
	}
	return false
}

func (m *SelfMatcher) isLocalIP(target netip.Addr) bool {
	m.mu.Lock()
	if m.fetched.IsZero() || time.Since(m.fetched) >= 10*time.Second {
		ips := make(map[netip.Addr]bool)
		if addrs, err := listInterfaceAddrs(); err == nil {
			for _, a := range addrs {
				var ip net.IP
				switch v := a.(type) {
				case *net.IPNet:
					ip = v.IP
				case *net.IPAddr:
					ip = v.IP
				}
				if ip == nil {
					continue
				}
				if na, ok := netip.AddrFromSlice(ip); ok {
					ips[na.Unmap().WithZone("")] = true
				}
			}
		}
		m.ips = ips
		m.fetched = time.Now()
	}
	ok := m.ips[target]
	m.mu.Unlock()
	return ok
}

// SystemResolverCache caches the OS's current DHCP/system DNS servers and can
// be invalidated immediately on Wi-Fi/route changes so captive-portal gateways
// are picked up without waiting for the TTL to expire.
type SystemResolverCache struct {
	ttl     time.Duration
	self    *SelfMatcher
	mu      sync.Mutex
	cached  []string
	fetched time.Time
}

func NewSystemResolverCache(ttl time.Duration) *SystemResolverCache {
	return NewSystemResolverCacheWithExclude(ttl, []string{":53"})
}

func NewSystemResolverCacheWithExclude(ttl time.Duration, exclude []string) *SystemResolverCache {
	return &SystemResolverCache{
		ttl:  ttl,
		self: NewSelfMatcher(exclude),
	}
}

func (c *SystemResolverCache) Lookup() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.fetched.IsZero() && time.Since(c.fetched) < c.ttl {
		return c.cached
	}
	c.cached = c.cached[:0:0]
	for _, ip := range getSystemUpstreamDNS() {
		hp := net.JoinHostPort(ip, "53")
		if c.self != nil && c.self.IsSelf(hp) {
			continue
		}
		c.cached = append(c.cached, hp)
	}
	c.fetched = time.Now()
	return c.cached
}

func (c *SystemResolverCache) Invalidate() {
	c.mu.Lock()
	c.fetched = time.Time{}
	c.mu.Unlock()
}

func SystemResolvers(ttl time.Duration) func() []string {
	return NewSystemResolverCache(ttl).Lookup
}

var getDomainResolvers = GetDomainResolvers

type domainSnapshot struct {
	domains map[string][]string
	fetched time.Time
}

// DomainCache caches per-domain OS DNS resolvers (e.g. macOS /etc/resolver/*
// and WireGuard/VPN split-DNS) and keeps them up to date both via a TTL
// fallback and event-driven OS watching (Watch).
type DomainCache struct {
	ttl            time.Duration
	self           *SelfMatcher
	onChange       func(domain string)
	onNetworkEvent func()

	snap atomic.Pointer[domainSnapshot]
	rmu  sync.Mutex
}

// SetOnNetworkEvent registers an optional callback invoked whenever the OS
// resolver watcher fires (e.g. Wi-Fi switch, DHCP lease, or VPN route event).
func (c *DomainCache) SetOnNetworkEvent(fn func()) {
	c.rmu.Lock()
	c.onNetworkEvent = fn
	c.rmu.Unlock()
}

// NewDomainCache creates a per-domain resolver cache.
// exclude lists this resolver's own listen addresses so it can never loop to itself.
// onChange (optional) is called for each domain added, removed, or modified on refresh.
func NewDomainCache(ttl time.Duration, exclude []string, onChange func(domain string)) *DomainCache {
	return &DomainCache{
		ttl:      ttl,
		self:     NewSelfMatcher(exclude),
		onChange: onChange,
	}
}

// Lookup returns the servers ("host:port") for the most specific matching
// domain suffix of name, refreshing if the cached snapshot has expired.
func (c *DomainCache) Lookup(name string) []string {
	if s := c.snap.Load(); s != nil && time.Since(s.fetched) < c.ttl {
		return LookupDomain(s.domains, name)
	}
	return LookupDomain(c.refresh(false), name)
}

// Refresh immediately reloads per-domain resolvers from the OS, updating the
// cache and invoking onChange for any domains that changed.
func (c *DomainCache) Refresh() map[string][]string {
	return c.refresh(true)
}

// Snapshot returns a copy of the currently cached domain->servers map without
// forcing a reload (loads once if never fetched).
func (c *DomainCache) Snapshot() map[string][]string {
	s := c.snap.Load()
	var domains map[string][]string
	if s != nil {
		domains = s.domains
	} else {
		domains = c.refresh(false)
	}
	out := make(map[string][]string, len(domains))
	for k, v := range domains {
		out[k] = append([]string(nil), v...)
	}
	return out
}

// Watch monitors OS resolver changes (e.g. /etc/resolver/* file events and
// VPN/route changes on macOS) and calls Refresh immediately when changes occur.
// Blocks until ctx is cancelled.
func (c *DomainCache) Watch(ctx context.Context) {
	watchDomainResolvers(ctx, func() {
		c.rmu.Lock()
		fn := c.onNetworkEvent
		c.rmu.Unlock()
		if fn != nil {
			fn()
		}
		c.Refresh()
	})
}

func (c *DomainCache) refresh(force bool) map[string][]string {
	var changed []string
	c.rmu.Lock()
	if !force {
		if s := c.snap.Load(); s != nil && time.Since(s.fetched) < c.ttl {
			c.rmu.Unlock()
			return s.domains
		}
	}
	var prev map[string][]string
	if s := c.snap.Load(); s != nil {
		prev = s.domains
	}
	next := filterDomainResolvers(getDomainResolvers(), c.self)
	c.snap.Store(&domainSnapshot{domains: next, fetched: time.Now()})
	if c.onChange != nil && prev != nil {
		changed = diffDomainResolvers(prev, next)
	}
	c.rmu.Unlock()
	for _, dom := range changed {
		c.onChange(dom)
	}
	return next
}

// DomainResolvers returns a lookup function backed by a DomainCache.
func DomainResolvers(ttl time.Duration, exclude []string, onChange func(domain string)) func(name string) []string {
	return NewDomainCache(ttl, exclude, onChange).Lookup
}

// LookupDomain returns the servers for the longest (most specific) domain suffix
// matching name (case-insensitive, trailing dot ignored). Single-label domains
// (e.g. /etc/resolver/consul or /etc/resolver/test) are matched too.
func LookupDomain(domains map[string][]string, name string) []string {
	if len(domains) == 0 {
		return nil
	}
	d := strings.ToLower(strings.Trim(strings.TrimSpace(name), "."))
	for d != "" {
		if srvs := domains[d]; len(srvs) > 0 {
			return srvs
		}
		i := strings.IndexByte(d, '.')
		if i < 0 {
			break
		}
		d = d[i+1:]
	}
	return nil
}

func parseExcludes(exclude []string) (addrs, ports, wildcardPorts map[string]bool) {
	addrs = map[string]bool{}
	ports = map[string]bool{"53": true}
	wildcardPorts = map[string]bool{}
	for _, e := range exclude {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		host, port, err := net.SplitHostPort(e)
		if err != nil {
			continue
		}
		if port != "" {
			ports[port] = true
		}
		if host == "" || host == "*" {
			if port != "" {
				wildcardPorts[port] = true
			}
			continue
		}
		if addr, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
			a := addr.Unmap().WithZone("")
			if a.IsUnspecified() {
				if port != "" {
					wildcardPorts[port] = true
				}
			} else {
				addrs[net.JoinHostPort(a.String(), port)] = true
			}
		}
	}
	return addrs, ports, wildcardPorts
}

// isSelfLoopback reports whether addr is 127.0.0.1 or ::1 (the loopback
// addresses blockerd listens on / intercepts). Other 127.0.0.0/8 aliases such
// as 127.0.0.5 are often dedicated local DNS proxies (VPN/split-DNS stubs) and
// must be allowed as per-domain nameservers.
func isSelfLoopback(addr netip.Addr) bool {
	a := addr.Unmap()
	return a == netip.AddrFrom4([4]byte{127, 0, 0, 1}) || a == netip.IPv6Loopback()
}

func filterDomainResolvers(in map[string][]string, self *SelfMatcher) map[string][]string {
	if len(in) == 0 {
		return map[string][]string{}
	}
	out := make(map[string][]string, len(in))
	for dom, srvs := range in {
		var kept []string
		for _, s := range srvs {
			if self != nil && self.IsSelf(s) {
				continue
			}
			if _, _, err := net.SplitHostPort(s); err != nil {
				continue
			}
			kept = append(kept, s)
		}
		if len(kept) > 0 {
			out[dom] = kept
		}
	}
	return out
}

func diffDomainResolvers(prev, next map[string][]string) []string {
	var changed []string
	for dom, oldSrvs := range prev {
		if !slices.Equal(oldSrvs, next[dom]) {
			changed = append(changed, dom)
		}
	}
	for dom := range next {
		if _, existed := prev[dom]; !existed {
			changed = append(changed, dom)
		}
	}
	return changed
}

func ApplyNetwork(req model.NetworkReq, dataDir string, pfPort int) error {
	var steps []func() error
	lanIf := ""
	if req.LanIf != nil {
		lanIf = *req.LanIf
	}
	if req.PF != nil {
		on := *req.PF
		steps = append(steps, func() error {
			if on {
				return plat.enablePF(pfPort, lanIf)
			}
			return plat.disablePF()
		})
	}
	if req.SysDNS != nil {
		on := *req.SysDNS
		step := func() error {
			if on {
				return Apply(dataDir)
			}
			return Restore(dataDir)
		}
		// DNS on: redirect first, then point the system at it.
		// DNS off: restore DNS first, so it never points at a dead resolver.
		if on {
			steps = append(steps, step)
		} else {
			steps = append([]func() error{step}, steps...)
		}
	}

	var errs []error
	for _, step := range steps {
		if err := step(); err != nil {
			errs = append(errs, err)
			if req.SysDNS != nil && *req.SysDNS { // enabling: stop at first failure
				break
			}
		}
	}
	return errors.Join(errs...)
}

// Apply sets 127.0.0.1 on every active network service. It is idempotent and
// safe to call periodically: new services (VPN, USB Ethernet) are picked up
// and their original DNS is recorded before being replaced.
func Apply(dir string) error {
	mu.Lock()
	defer mu.Unlock()
	return apply(dir)
}

func apply(dir string) error {
	svcs, err := plat.services()
	if err != nil {
		return err
	}
	bk := load(dir)
	changed := false
	for _, svc := range svcs {
		cur, err := plat.current(svc)
		if err != nil {
			continue
		}
		if len(cur) == 1 && cur[0] == local {
			continue
		}
		if _, known := bk[svc]; !known {
			bk[svc] = cur
		}
		if err := save(dir, bk); err != nil { // persist BEFORE changing anything
			return err
		}
		if err := plat.set(svc, []string{local}); err != nil {
			return err
		}
		changed = true
	}
	if changed {
		plat.flush()
	}
	return nil
}

// Restore puts every service back to its recorded DNS and deletes the backup.
func Restore(dir string) error {
	mu.Lock()
	defer mu.Unlock()
	bk := load(dir)
	var firstErr error
	for svc, servers := range bk {
		if err := plat.set(svc, servers); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr == nil {
		_ = os.Remove(backupPath(dir))
	}
	plat.flush()
	return firstErr
}

// ApplyPrimary points only the *current* network service at 127.0.0.1 and puts
// every other service we touched back. Call periodically: it follows
// Wi-Fi <-> Ethernet switches. Falls back to Apply (all services) if the
// primary service cannot be determined (e.g. on a VPN tunnel).
func ApplyPrimary(dir string) error {
	mu.Lock()
	defer mu.Unlock()
	primary, err := plat.primary()
	if err != nil {
		return apply(dir)
	}
	bk := load(dir)
	changed := false
	for svc, orig := range bk {
		if svc != primary && plat.set(svc, orig) == nil {
			delete(bk, svc)
			changed = true
		}
	}
	cur, err := plat.current(primary)
	if err != nil {
		return err
	}
	if len(cur) != 1 || cur[0] != local {
		if _, known := bk[primary]; !known {
			bk[primary] = cur
		}
		if err := save(dir, bk); err != nil { // persist BEFORE changing anything
			return err
		}
		if err := plat.set(primary, []string{local}); err != nil {
			return err
		}
		changed = true
	} else if changed {
		_ = save(dir, bk)
	}
	if changed {
		plat.flush()
	}
	return nil
}
