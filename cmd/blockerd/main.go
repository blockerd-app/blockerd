package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/grandcat/zeroconf"
	"github.com/blockerd-app/blockerd/internal/alerts"
	"github.com/blockerd-app/blockerd/internal/api"
	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/discovery"
	"github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/ext"
	"github.com/blockerd-app/blockerd/internal/localdns"
	"github.com/blockerd-app/blockerd/internal/model"
	"github.com/blockerd-app/blockerd/internal/pqtls"
	"github.com/blockerd-app/blockerd/internal/relay"
	"github.com/blockerd-app/blockerd/internal/secret"
	"github.com/blockerd-app/blockerd/internal/store"
	"github.com/blockerd-app/blockerd/internal/sysdns"
	"github.com/blockerd-app/blockerd/web"
)

func main() {
	if platformMain() {
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	runServer(ctx, stop)
}

// runServer parses flags and runs blockerd until ctx is cancelled, either by an
// OS signal (console mode) or by a service control handler calling stop (Windows
// service mode, see service_windows.go).
func runServer(ctx context.Context, stop context.CancelFunc) {
	defName, _ := os.Hostname()
	var (
		dnsAddr       = flag.String("dns", env("BLOCKERD_DNS", ":53"), "DNS listen address")
		httpAddr      = flag.String("http", env("BLOCKERD_HTTP", "127.0.0.1:8553"), "dashboard/API listen address")
		mode          = flag.String("mode", env("BLOCKERD_MODE", "auto"), "operating mode: auto | standalone | server")
		dataDir       = flag.String("data", env("BLOCKERD_DATA", defaultDataDir()), "data directory")
		upstreams     = flag.String("upstream", env("BLOCKERD_UPSTREAM", "1.1.1.1:53,9.9.9.9:53"), "comma-separated upstream resolvers (ip:port, or https://host/path for DNS-over-HTTPS)")
		debugMode     = flag.Bool("debug", envBool("BLOCKERD_DEBUG"), "enable debug mode and local dev origins")
		manageDNS     = flag.Bool("sysdns", false, "point macOS network services at this resolver (needs root)")
		usePF         = flag.Bool("pf", false, "redirect :53 -> -pf-port with pf instead of binding :53 (needs root)")
		pfPort        = flag.Int("pf-port", 5300, "unprivileged DNS port used with -pf")
		pfLanIf       = flag.String("pf-lan-if", "", "with -pf: also serve LAN clients on this interface (e.g. en0)")
		listDays      = flag.Int("retain-days", 30, "days of query log to keep")
		listRefresh   = flag.Duration("list-refresh", envDuration("BLOCKERD_LIST_REFRESH", 24*time.Hour), "how often to refresh enabled blocklists and categories")
		catCatalogURL = flag.String("category-catalog-url", env("BLOCKERD_CATEGORY_CATALOG_URL", "https://downloads.blockerd.app/lists/catalog.json"), "optional URL to a remote category catalog.json manifest")
		token         = flag.String("token", lookupEnv("BLOCKERD_TOKEN"), "API token (auto-generated when -http is not loopback)")
		advertise  = flag.Bool("advertise", envBool("BLOCKERD_ADVERTISE"), "announce this server on the LAN via Bonjour (_blocker._tcp)")
		dnsPublic  = flag.Int("dns-public-port", envInt("BLOCKERD_DNS_PUBLIC_PORT"), "DNS port clients should use when it differs from the listen port (containers with published ports)")
		pageCap    = flag.Int("page-count-cap", envIntOr("BLOCKERD_PAGE_COUNT_CAP", 10000), "query log: count at most this many matches for searches and filters (unfiltered totals are always exact)")
		slowMs     = flag.Int("slow-ms", envIntOr("BLOCKERD_SLOW_MS", 150), "log DNS queries slower than this many ms (0 = off)")
		stale      = flag.Duration("stale", envDuration("BLOCKERD_STALE", time.Hour), "serve expired answers for this long while refreshing them in the background (0 = off)")
		dnsWorkers          = flag.Int("dns-workers", envIntOr("BLOCKERD_DNS_WORKERS", 4), "background workers for async cache and log writes")
		dnsQueue            = flag.Int("dns-queue", envIntOr("BLOCKERD_DNS_QUEUE", 8192), "buffer size for async DNS post-query worker queue")
		dnsListeners        = flag.Int("dns-listeners", envInt("BLOCKERD_DNS_LISTENERS"), "SO_REUSEPORT UDP listeners (0 = auto: min(NumCPU, 8) on Unix, 1 on Windows)")
		logQueries          = flag.Bool("log-queries", envBoolOr("BLOCKERD_LOG_QUERIES", true), "persist DNS query logs to SQLite (disable on high-QPS stateless edge nodes)")
		rateLimitQPS        = flag.Int("rate-limit-qps", envInt("BLOCKERD_RATE_LIMIT_QPS"), "optional per-client-IP DNS rate limit in QPS (0 = disabled)")
		rateLimitBurst      = flag.Int("rate-limit-burst", envInt("BLOCKERD_RATE_LIMIT_BURST"), "per-client-IP DNS burst size (0 = 2x rate-limit-qps)")
		maxUpstreamInflight = flag.Int("max-upstream-inflight", envIntOr("BLOCKERD_MAX_UPSTREAM_INFLIGHT", 1024), "max concurrent upstream DNS cache-miss lookups (0 = unlimited)")
		enroll     = flag.String("enroll", env("BLOCKERD_ENROLL", "auto"), "how clients get a token: auto | approve | off")
		name       = flag.String("name", env("BLOCKERD_NAME", defName), "server name shown to clients")
		relayMode  = flag.Bool("relay", false, "Mac client mode: forward 127.0.0.1:53 to a discovered Blocker server")
		relayDNS   = flag.String("relay-dns", "127.0.0.1:53", "relay mode: DNS listen address")
		relayCtl   = flag.String("relay-control", "127.0.0.1:8053", "relay mode: control API (token protected)")
		fallback   = flag.String("fallback", "1.1.1.1:53,9.9.9.9:53", "relay mode: resolvers used while the server is unreachable")
		cfgPath    = flag.String("config", "", "path to config.json")

		doh                 = flag.Bool("doh", envBool("BLOCKERD_DOH"), "enable DNS-over-HTTPS (RFC 8484) on -doh-addr")
		dohAddr             = flag.String("doh-addr", env("BLOCKERD_DOH_ADDR", ":8443"), "DNS-over-HTTPS listen address")
		dohCert             = flag.String("doh-cert", env("BLOCKERD_DOH_CERT", ""), "DNS-over-HTTPS/DoT: TLS certificate PEM path (unused with -doh-autocert-domain)")
		dohKey              = flag.String("doh-key", env("BLOCKERD_DOH_KEY", ""), "DNS-over-HTTPS/DoT: TLS key PEM path (unused with -doh-autocert-domain)")
		dohAutocertDomain   = flag.String("doh-autocert-domain", env("BLOCKERD_DOH_AUTOCERT_DOMAIN", ""), "DNS-over-HTTPS/DoT: public hostname to auto-issue a Let's Encrypt cert for via TLS-ALPN-01 (needs -doh-addr reachable as this host's :443)")
		dohAutocertCacheDir = flag.String("doh-autocert-cache-dir", env("BLOCKERD_DOH_AUTOCERT_CACHE_DIR", ""), "DNS-over-HTTPS/DoT: where autocert caches issued certs (default: <data>/autocert)")
		dohTrustXFF         = flag.Bool("doh-trust-xff", envBool("BLOCKERD_DOH_TRUST_XFF"), "DNS-over-HTTPS: trust X-Forwarded-For for client IP (only behind a trusted reverse proxy)")
		dot                 = flag.Bool("dot", envBool("BLOCKERD_DOT"), "enable DNS-over-TLS (RFC 7858) on -dot-addr")
		dotAddr             = flag.String("dot-addr", env("BLOCKERD_DOT_ADDR", ":853"), "DNS-over-TLS listen address")
		pqTLS               = flag.String("pq-tls", env("BLOCKERD_PQ_TLS", pqtls.ModeHybrid), "post-quantum TLS key exchange mode (NIST FIPS 203 ML-KEM): hybrid | strict")

		syncFrom       = flag.String("sync-from", env("BLOCKERD_SYNC_FROM", ""), "HA replica mode: Primary server base URL to sync rules/lists/categories from (e.g. https://primary:8553)")
		syncToken      = flag.String("sync-token", env("BLOCKERD_SYNC_TOKEN", ""), "HA sync bearer token (on Primary: dedicated read-only sync token; on Replica: token for Primary)")
		syncInterval   = flag.Duration("sync-interval", envDuration("BLOCKERD_SYNC_INTERVAL", 30*time.Second), "HA replica sync poll interval")
		allowedHosts   = flag.String("allowed-hosts", env("BLOCKERD_ALLOWED_HOSTS", ""), "comma-separated extra HTTP Host headers allowed (e.g. dns.corp.internal,*.corp.internal)")
		metricsPublic  = flag.Bool("metrics-public", envBool("BLOCKERD_METRICS_PUBLIC"), "allow unauthenticated Prometheus scraping of GET /metrics (default requires admin or sync token when API token is set)")
		enablePprof    = flag.Bool("pprof", envBool("BLOCKERD_PPROF"), "enable Go runtime profiling endpoints under /debug/pprof/ (requires admin token when auth is enabled)")
		dbURL          = flag.String("db-url", env("BLOCKERD_DB_URL", ""), "optional PostgreSQL DSN (postgres://...) for shared control plane and centralized query logs (default: local SQLite)")
		dbMaxConns     = flag.Int("db-max-conns", envIntOr("BLOCKERD_DB_MAX_CONNS", 25), "max open database connections when using PostgreSQL")
		migrateFrom    = flag.String("migrate-from", "", "one-shot migration: copy an existing SQLite data directory into -db-url PostgreSQL and exit")
		migrateQueries = flag.Bool("migrate-queries", false, "with -migrate-from: also migrate historical query log rows into PostgreSQL")

		memoryProfile = flag.String("memory-profile", env("BLOCKERD_MEMORY_PROFILE", "default"), "memory preset: default | low (512MB-1GB SBCs/Pi Zero) | high")
		memoryLimitMB = flag.Int("memory-limit-mb", envInt("BLOCKERD_MEMORY_LIMIT_MB"), "optional Go runtime soft memory limit in MiB (0 = profile default)")
		dnsCacheSize  = flag.Int("dns-cache-size", envInt("BLOCKERD_DNS_CACHE_SIZE"), "max in-memory DNS response cache entries (0 = profile default)")
		sqliteCacheMB = flag.Int("sqlite-cache-mb", envInt("BLOCKERD_SQLITE_CACHE_MB"), "SQLite page cache size in MiB per connection (0 = profile default)")
		sqliteMmapMB  = flag.Int("sqlite-mmap-mb", envIntNonNegOr("BLOCKERD_SQLITE_MMAP_MB", -1), "SQLite mmap_size in MiB (-1 = profile default, 0 = disable mmap)")
	)
	if p := ext.Active(); p != nil {
		p.RegisterFlags()
	}
	flag.Parse()
	cliSet := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { cliSet[f.Name] = true })
	cfgSet := applyConfig(*cfgPath)
	httpExplicit := cliSet["http"] || lookupEnv("BLOCKERD_HTTP") != "" || cfgSet["http"]

	effectiveMode, err := resolveMode(*mode, *httpAddr, *advertise, *pfLanIf)
	if err != nil {
		log.Fatal(err)
	}
	switch effectiveMode {
	case "standalone":
		*enroll = "off"
		*advertise = false
	case "server":
		if !httpExplicit {
			*httpAddr = "0.0.0.0:8553"
		}
	}
	if *listRefresh <= 0 {
		*listRefresh = 24 * time.Hour
	}

	if *enroll != "auto" && *enroll != "approve" && *enroll != "off" {
		log.Fatal("-enroll must be auto, approve or off")
	}
	memTuning, err := resolveMemoryProfile(*memoryProfile, memoryOverrides{
		MemoryLimitMB: *memoryLimitMB,
		DNSCacheSize:  *dnsCacheSize,
		SQLiteCacheMB: *sqliteCacheMB,
		SQLiteMmapMB:  *sqliteMmapMB,
	})
	if err != nil {
		log.Fatal(err)
	}
	applyRuntimeMemoryTuning(memTuning)
	hasMemOverride := *memoryLimitMB > 0 || *dnsCacheSize > 0 || *sqliteCacheMB > 0 || *sqliteMmapMB >= 0
	logMemoryTuning(memTuning, hasMemOverride)
	if *doh && *dohAutocertDomain == "" && (*dohCert == "" || *dohKey == "") {
		log.Fatal("-doh requires either -doh-cert/-doh-key or -doh-autocert-domain")
	}
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)

	if *relayMode {
		cfg := relay.Config{Data: *dataDir, DNS: *relayDNS, Control: *relayCtl}
		for _, f := range strings.Split(*fallback, ",") {
			if f = strings.TrimSpace(f); f != "" {
				cfg.Fallback = append(cfg.Fallback, f)
			}
		}
		if err := relay.Run(ctx, cfg); err != nil {
			log.Fatalf("relay: %v", err)
		}
		return
	}

	st, err := store.OpenWithConfig(store.Config{
		DataDir:             *dataDir,
		DBURL:               *dbURL,
		MaxConns:            *dbMaxConns,
		NodeID:              *name,
		SQLiteWriterCacheMB: memTuning.SQLiteWriterCacheMB,
		SQLiteReaderCacheMB: memTuning.SQLiteReaderCacheMB,
		SQLiteMmapMB:        memTuning.SQLiteMmapMB,
		SQLiteDisableMmap:   memTuning.SQLiteDisableMmap,
		SQLiteMaxReaders:    memTuning.SQLiteMaxReaders,
	})
	if err != nil {
		log.Fatalf("store: %v", err)
	}
	defer st.Close()
	st.SetCountCap(*pageCap)

	if st.Dialect() == store.DialectPostgres {
		log.Printf("database: postgres (%s, max_conns=%d, node=%s)", store.RedactDSN(*dbURL), *dbMaxConns, *name)
	} else {
		log.Printf("database: sqlite (%s)", filepath.Join(*dataDir, "blocker.db"))
	}

	if srcDir := strings.TrimSpace(*migrateFrom); srcDir != "" {
		stats, err := store.MigrateSQLiteToPostgres(srcDir, st, *migrateQueries)
		if err != nil {
			log.Fatalf("migrate sqlite -> postgres: %v", err)
		}
		log.Printf("migration complete: settings=%d lists=%d clients=%d client_ips=%d tokens=%d categories=%d rules=%d threats=%d queries=%d",
			stats.Settings, stats.Lists, stats.Clients, stats.ClientIPs, stats.ClientTokens, stats.Categories, stats.Rules, stats.ThreatEvents, stats.Queries)
		return
	}

	gravity, err := store.OpenGravityWithConfig(*dataDir, store.GravityConfig{
		CacheMB:      memTuning.GravityCacheMB,
		MaxOpenConns: memTuning.GravityMaxOpenConns,
		MaxIdleConns: memTuning.GravityMaxIdleConns,
	})
	if err != nil {
		log.Fatalf("gravity: %v", err)
	}
	defer gravity.Close()

	serverID, _ := st.Setting("server_id")
	if serverID == "" {
		serverID = secret.NewID()
		_ = st.SetSetting("server_id", serverID)
	}

	matcher := blocklist.NewMatcher(gravity)
	matcher.SetDecisionCacheMax(memTuning.DecisionCacheSize)
	matcher.SetOnBlock(func(d string) {
		go func() {
			if _, err := st.UpsertRule(d, "deny", true, nil); err != nil {
				log.Printf("persist dynamic ad rule %q: %v", d, err)
			}
		}()
	})
	if v, _ := st.Setting("blocking"); v == "off" {
		matcher.SetEnabled(false)
	}

	var defaultUps []string
	for _, u := range strings.Split(*upstreams, ",") {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		norm, err := dns.NormalizeUpstream(u)
		if err != nil {
			log.Fatalf("%v", err)
		}
		defaultUps = append(defaultUps, norm)
	}
	if len(defaultUps) == 0 {
		log.Fatal("no upstream resolvers configured")
	}

	ups := append([]string(nil), defaultUps...)
	if saved, ok, err := st.Upstreams(); err != nil {
		log.Printf("load saved upstreams: %v (using startup defaults)", err)
	} else if ok {
		if norm, err := dns.NormalizeUpstreams(saved); err != nil {
			log.Printf("invalid saved upstreams: %v (using startup defaults)", err)
		} else {
			ups = norm
		}
	}

	listen := *dnsAddr
	if *usePF {
		listen = net.JoinHostPort("127.0.0.1", strconv.Itoa(*pfPort))
		if *pfLanIf != "" {
			listen = ":" + strconv.Itoa(*pfPort)
		}
	}
	selfExcludes := []string{listen}
	if *usePF && *pfLanIf != "" {
		selfExcludes = append(selfExcludes, ":53")
	}
	selfMatcher := sysdns.NewSelfMatcher(selfExcludes)

	// DNS servers the OS is configured with: used for captive-portal probes and
	// fallback when configured upstreams fail or return no answer / NXDOMAIN.
	// Disabled in server mode so a LAN DNS server (e.g. Raspberry Pi configured
	// as the router's DHCP DNS) never loops back into itself or through the router.
	systemDNSCache := sysdns.NewSystemResolverCacheWithExclude(10*time.Second, selfExcludes)
	var systemDNS func() []string
	if effectiveMode != "server" {
		systemDNS = systemDNSCache.Lookup
	}

	// Blocklist downloads resolve hostnames via a plain upstream directly, never via
	// the system resolver (which may point back at us -> loop); this bootstrap
	// resolver doesn't need to be encrypted, just not a DoH URL (UDP can't dial those).
	fallbackBootstrap := "1.1.1.1:53"
	for _, u := range ups {
		if !dns.IsDoHUpstream(u) && !selfMatcher.IsSelf(u) {
			fallbackBootstrap = u
			break
		}
	}
	var handler *dns.Handler
	bootstrapUpstream := func() string {
		if handler != nil {
			for _, u := range handler.GetUpstreams() {
				if !dns.IsDoHUpstream(u) && !selfMatcher.IsSelf(u) {
					return u
				}
			}
		}
		return fallbackBootstrap
	}
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Resolver: &net.Resolver{PreferGo: true, Dial: func(c context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(c, "udp", bootstrapUpstream())
		}},
	}
	rawDialer := &net.Dialer{Timeout: 10 * time.Second}
	dialContext := func(ctx context.Context, network, addr string) (net.Conn, error) {
		if host, port, err := net.SplitHostPort(addr); err == nil && strings.HasSuffix(strings.ToLower(strings.TrimSuffix(host, ".")), ".local") {
			if ips := localdns.LookupMDNS(ctx, host, 2*time.Second); len(ips) > 0 {
				var lastErr error
				for _, ip := range ips {
					c, derr := rawDialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
					if derr == nil {
						return c, nil
					}
					lastErr = derr
				}
				return nil, lastErr
			}
			return rawDialer.DialContext(ctx, network, addr)
		}
		return dialer.DialContext(ctx, network, addr)
	}
	pqMode, err := pqtls.NormalizeMode(*pqTLS)
	if err != nil {
		log.Fatal(err)
	}
	pqExplicit := cliSet["pq-tls"] || lookupEnv("BLOCKERD_PQ_TLS") != "" || cfgSet["pq-tls"]
	dns.SetUpstreamPQMode(pqMode)
	log.Printf("post-quantum tls ready: mode=%s standard=%q groups=%v", pqMode, pqtls.Standard, pqtls.SupportedGroupNames())

	newHTTPTransport := func() *http.Transport {
		return &http.Transport{
			DialContext:       dialContext,
			Proxy:             http.ProxyFromEnvironment,
			TLSClientConfig:   pqtls.ClientConfig(pqMode),
			ForceAttemptHTTP2: true,
		}
	}
	mgr := &blocklist.Manager{
		Store: st, Gravity: gravity, Matcher: matcher, Dir: filepath.Join(*dataDir, "lists"),
		CatalogURL: *catCatalogURL,
		Client:     &http.Client{Transport: newHTTPTransport()},
	}

	// Query pipeline: DNS handler -> (SQLite batch writer, SSE hub), never blocking.
	hub := api.NewHub()
	var (
		qch        chan model.Query
		logDropped atomic.Uint64
	)
	if *logQueries {
		qch = make(chan model.Query, memTuning.QueryLogBufSize)
		go st.RunLogger(ctx, qch)
	} else {
		log.Printf("query log persistence disabled (-log-queries=false)")
	}
	cache := dns.NewCache(memTuning.DNSCacheSize)
	cache.StaleFor = *stale
	mgr.OnRefresh = func() { cache.Flush() }
	workerPool := dns.NewWorkerPool(*dnsWorkers, *dnsQueue)
	var domainCache *sysdns.DomainCache
	domainCache = sysdns.NewDomainCache(5*time.Second, selfExcludes, func(dom string) {
		cache.Delete(dom, 0, true)
		if handler != nil {
			handler.ClearSystemDown()
		}
		log.Printf("per-domain resolver updated: %s -> %v", dom, domainCache.Lookup(dom))
	})
	domainCache.SetOnNetworkEvent(func() {
		systemDNSCache.Invalidate()
		if handler != nil {
			handler.ClearSystemDown()
		}
	})
	// Optional commercial Pro extension (licensing, Layer 1 Threat Intel, Layer 2 AI Analyst, Portal SSO).
	var extRT *ext.Runtime
	if p := ext.Active(); p != nil {
		extRT = p.Init(ext.InitParams{
			Ctx:        ctx,
			Store:      st,
			Matcher:    matcher,
			Cache:      cache,
			HTTPClient: &http.Client{Timeout: 60 * time.Second, Transport: newHTTPTransport()},
			ServerName: *name,
			Version:    api.Version,
		})
	}

	rl := dns.NewRateLimiter(*rateLimitQPS, *rateLimitBurst)
	if rl != nil {
		log.Printf("dns rate limiting enabled: %d QPS/IP (burst %d)", *rateLimitQPS, *rateLimitBurst)
	}
	var lastLocalPolicyRev atomic.Int64
	bumpLocalPolicy := func() {
		if st.Dialect() == store.DialectPostgres {
			if rev, err := st.BumpPolicyRev(); err == nil {
				lastLocalPolicyRev.Store(rev)
			}
		}
	}

	localDNS, err := localdns.New(st, selfExcludes...)
	if err != nil {
		log.Printf("local dns init warning: %v", err)
	}
	alertMgr := alerts.NewManager(st, *name, &http.Client{
		Timeout:   8 * time.Second,
		Transport: newHTTPTransport(),
	})
	alertMgr.Run(ctx)
	mgr.OnListError = func(listURL, errMsg string) {
		alertMgr.Notify(alerts.Event{
			Type:     alerts.EventBlocklistError,
			Severity: "warning",
			Title:    "Blocklist Refresh Failed",
			Message:  fmt.Sprintf("Failed to update blocklist: %s", errMsg),
			DedupKey: listURL,
			Details:  map[string]string{"list": listURL, "error": errMsg},
		})
	}
	st.OnNewClientIP = func(ip string) {
		alertMgr.Notify(alerts.Event{
			Type:     alerts.EventNewClient,
			Severity: "info",
			Title:    "New Client Device Detected",
			Message:  fmt.Sprintf("A new device (%s) started sending DNS queries to BlockerD.", ip),
			DedupKey: ip,
			Details:  map[string]string{"ip": ip},
		})
	}
	st.OnThreatEvent = func(e store.ThreatEvent) {
		sev := "warning"
		if e.Score >= 85 || e.Action == "auto_blocked" {
			sev = "critical"
		}
		alertMgr.Notify(alerts.Event{
			Type:     alerts.EventThreatAlert,
			Severity: sev,
			Title:    fmt.Sprintf("Threat Detected (%s · %d/100)", strings.ToUpper(e.Kind), e.Score),
			Message:  fmt.Sprintf("Domain %s flagged for client %s (%s).", e.Domain, e.Client, e.Action),
			DedupKey: e.Apex + ":" + e.Kind,
			Details: map[string]string{
				"domain": e.Domain,
				"client": e.Client,
				"kind":   e.Kind,
				"score":  fmt.Sprintf("%d/100", e.Score),
				"action": e.Action,
			},
		})
	}

	localDNS.SetIsSelf(selfMatcher.IsSelf)
	discoverer := &discovery.Discoverer{
		Store:          st,
		LocalDNS:       localDNS,
		IsSelfUpstream: selfMatcher.IsSelf,
		OnChange: func() {
			bumpLocalPolicy()
		},
	}
	st.OnNewClient = discoverer.TriggerAsync
	localDNS.SetOnChange(func() {
		cache.Flush()
		bumpLocalPolicy()
		discoverer.TriggerAsync()
	})
	go discoverer.Run(ctx, 5*time.Minute)

	var syncThreatCheck func(domain, qtype, client string) bool
	if extRT != nil {
		syncThreatCheck = extRT.CheckSync
	}
	handler = &dns.Handler{
		Matcher: matcher, LocalDNS: localDNS, Upstreams: ups, SystemDNS: systemDNS, DomainDNS: domainCache.Lookup,
		SyncThreatCheck:      syncThreatCheck,
		DisableCaptivePortal: effectiveMode == "server",
		IsSelfUpstream:       selfMatcher.IsSelf,
		Cache:                cache,
		RateLimiter:          rl,
		MaxUpstreamInflight:  *maxUpstreamInflight,
		SlowMs:               *slowMs,
		WorkerPool:           workerPool,
		OnUpstreamFail: func(domain string) {
			alertMgr.Notify(alerts.Event{
				Type:     alerts.EventUpstreamDown,
				Severity: "critical",
				Title:    "Upstream DNS Resolution Failed",
				Message:  fmt.Sprintf("All configured upstream DNS resolvers failed to answer %s.", domain),
				DedupKey: "upstream_down",
				Details:  map[string]string{"domain": domain},
			})
		},
		OnQuery: func(q model.Query) {
			if qch != nil {
				select {
				case qch <- q:
				default:
					logDropped.Add(1)
				}
			}
			if extRT != nil && extRT.Observe != nil {
				extRT.Observe(q)
			}
			hub.Publish(q)
		},
	}
	localDNS.SetResolver(handler.ResolveExternal)
	localDNS.SetForwarder(handler.ForwardGuarded)
	if savedRemote, _ := st.Setting("remote_dns"); strings.TrimSpace(savedRemote) != "" {
		if norm, err := dns.NormalizeRemoteDNS(savedRemote); err != nil {
			log.Printf("ignoring invalid saved remote_dns %q: %v", savedRemote, err)
		} else {
			handler.SetRemoteDNS(norm)
			log.Printf("restored remote dns forwarding -> %s", norm)
		}
	}

	srv, err := dns.StartWithOptions(listen, handler, dns.ServerOptions{UDPListeners: *dnsListeners})
	if err != nil {
		log.Fatalf("dns listen %s: %v", listen, err)
	}
	var sysList []string
	if systemDNS != nil {
		sysList = systemDNS()
	}
	log.Printf("dns listening on %s (%d UDP listeners, mode=%s, upstreams first %v, fallback system resolvers %v)", listen, srv.Listeners(), effectiveMode, ups, sysList)
	if dr := domainCache.Refresh(); len(dr) > 0 {
		log.Printf("per-domain resolvers loaded: %v", dr)
	}
	go domainCache.Watch(ctx)

	encMgr := &dns.EncryptedManager{
		Handler: handler,
		DataDir: *dataDir,
	}
	encCfg := dns.DefaultEncryptedConfig()
	if encCfg.Hostname == "" {
		encCfg.Hostname = *name
	}
	if rawEnc, _ := st.Setting("encrypted_dns"); strings.TrimSpace(rawEnc) != "" {
		if err := json.Unmarshal([]byte(rawEnc), &encCfg); err != nil {
			log.Printf("encrypted dns saved config invalid (ignoring): %v", err)
		}
	}
	// Honor explicit CLI/env flags if provided at startup.
	if *doh {
		encCfg.DOHEnabled = true
		encCfg.DOHAddr = *dohAddr
		encCfg.DOHTrustXFF = *dohTrustXFF
	}
	if *dot {
		encCfg.DOTEnabled = true
		encCfg.DOTAddr = *dotAddr
	}
	if *dohAutocertDomain != "" {
		encCfg.CertMode = dns.CertModeAutocert
		encCfg.AutocertDomain = *dohAutocertDomain
		if encCfg.Hostname == "" {
			encCfg.Hostname = *dohAutocertDomain
		}
	} else if *dohCert != "" || *dohKey != "" {
		encCfg.CertMode = dns.CertModeFiles
		encCfg.CertFile = *dohCert
		encCfg.KeyFile = *dohKey
	}
	if *dohAutocertCacheDir != "" {
		encCfg.AutocertCacheDir = *dohAutocertCacheDir
	}
	if pqExplicit {
		encCfg.PQMode = pqMode
	}

	if err := encMgr.Apply(encCfg); err != nil {
		if *doh || *dot {
			log.Fatalf("encrypted dns startup: %v", err)
		}
		log.Printf("encrypted dns restore warning: %v", err)
	}
	encStatus := encMgr.Status()
	dohPort := 0
	if encStatus.DOHRunning {
		if _, p, err := net.SplitHostPort(encStatus.Config.DOHAddr); err == nil {
			dohPort, _ = strconv.Atoi(p)
		}
		log.Printf("doh listening on %s", encStatus.Config.DOHAddr)
	}
	if encStatus.DOTRunning {
		log.Printf("dot listening on %s", encStatus.Config.DOTAddr)
	}

	if *usePF {
		if err := sysdns.EnablePF(*pfPort, *pfLanIf); err != nil {
			log.Fatalf("pf: %v", err)
		}
		log.Printf("pf redirect 53 -> %d enabled", *pfPort)
	}
	if !*manageDNS && sysdns.HasBackup(*dataDir) {
		// An earlier run pointed the system at us. Interception is pf-only now, so give DNS back.
		if err := sysdns.Restore(*dataDir); err != nil {
			log.Printf("sysdns restore: %v", err)
		}
	}
	if *manageDNS {
		if err := sysdns.Apply(*dataDir); err != nil {
			log.Printf("sysdns apply: %v", err)
		}
		go func() { // pick up new network services (VPN, USB ethernet, ...)
			t := time.NewTicker(30 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-t.C:
					if err := sysdns.Apply(*dataDir); err != nil {
						log.Printf("sysdns apply: %v", err)
					}
				case <-ctx.Done():
					return
				}
			}
		}()
	}

	go mgr.Run(ctx, *listRefresh)
	go func() {
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			days := st.RetainDays(*listDays)
			_ = st.Prune(time.Duration(days) * 24 * time.Hour)
			_ = st.PruneThreatEvents(time.Duration(days) * 24 * time.Hour)
			select {
			case <-t.C:
			case <-ctx.Done():
				return
			}
		}
	}()

	// Standalone-server settings: API token, DNS port clients should use, Bonjour.
	dnsPort := 53
	if !*usePF {
		if _, p, err := net.SplitHostPort(*dnsAddr); err == nil {
			if n, err := strconv.Atoi(p); err == nil {
				dnsPort = n
			}
		}
	}
	if *dnsPublic > 0 {
		dnsPort = *dnsPublic
	}
	httpHost, httpPortStr, _ := net.SplitHostPort(*httpAddr)
	tok := *token
	if tok == "" && !isLoopback(httpHost) {
		var err error
		if tok, err = secret.Load(filepath.Join(*dataDir, "api-token"), 0o600, ""); err != nil {
			log.Fatalf("api token: %v", err)
		}
		log.Printf("API is reachable from the network: token stored in %s", filepath.Join(*dataDir, "api-token"))
	}
	if *advertise && isLoopback(httpHost) {
		log.Fatalf("-advertise needs a network-reachable portal: Bonjour announces this machine's LAN address, so a listener on %s cannot be reached. Use e.g. -http 0.0.0.0:%s", *httpAddr, httpPortStr)
	}
	if *advertise {
		apiPort, _ := strconv.Atoi(httpPortStr)
		txt := []string{"dns=" + strconv.Itoa(dnsPort), "v=1"}
		if *doh && dohPort > 0 {
			txt = append(txt, "doh="+strconv.Itoa(dohPort))
		}
		zs, err := zeroconf.Register(*name, "_blocker._tcp", "local.", apiPort, txt, nil)
		if err != nil {
			log.Printf("bonjour: %v", err)
		} else {
			defer zs.Shutdown()
			log.Printf("advertising %q as _blocker._tcp on port %d", *name, apiPort)
		}
	}

	if !*advertise {
		log.Printf("discovery: GET http://%s/api/discovery works, but this server is not announced on the network (use -advertise with a non-loopback -http)", *httpAddr)
	}

	ui, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		log.Fatal(err)
	}

	var ready atomic.Bool
	ready.Store(true)

	var syncer *api.ReplicaSyncer
	if primary := strings.TrimSpace(*syncFrom); primary != "" {
		syncer = &api.ReplicaSyncer{
			PrimaryURL:       primary,
			Token:            strings.TrimSpace(*syncToken),
			Interval:         *syncInterval,
			Client:           &http.Client{Timeout: 15 * time.Second, Transport: newHTTPTransport()},
			Store:            st,
			Mgr:              mgr,
			DNS:              handler,
			DefaultUpstreams: defaultUps,
			Cache:            cache,
			OnLocalDNSChange: func() {
				if err := localDNS.Reload(); err != nil {
					log.Printf("reload local dns after sync: %v", err)
				}
			},
		}
		log.Printf("HA replica sync enabled: primary=%s interval=%s", primary, *syncInterval)
		go syncer.Run(ctx)
	}

	// When sharing a PostgreSQL database across multiple BlockerD nodes, watch
	// policy_rev so edits made on sibling nodes reload local matcher, upstreams,
	// Local DNS, and flush cache automatically within seconds.
	if st.Dialect() == store.DialectPostgres {
		go st.WatchPolicyRev(ctx, 5*time.Second, lastLocalPolicyRev.Load, func(rev int64) {
			log.Printf("shared postgres policy_rev=%d changed on sibling node; reloading local state", rev)
			if saved, ok, err := st.Upstreams(); err == nil {
				if ok {
					if norm, err := dns.NormalizeUpstreams(saved); err == nil {
						handler.SetUpstreams(norm)
					}
				} else {
					handler.SetUpstreams(defaultUps)
				}
			}
			if err := localDNS.Reload(); err != nil {
				log.Printf("reload local dns: %v", err)
			}
			cache.Flush()
			go func() {
				rctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
				defer cancel()
				_ = mgr.Refresh(rctx, false)
			}()
		})
	}

	var extraHosts []string
	for _, h := range strings.Split(*allowedHosts, ",") {
		if h = strings.TrimSpace(h); h != "" {
			extraHosts = append(extraHosts, h)
		}
	}

	apiSrv := &api.Server{
		DataDir:          *dataDir,
		PFPort:           *pfPort,
		SysDNS:           *manageDNS,
		UsePF:            *usePF,
		Store:            st,
		Matcher:          matcher,
		Mgr:              mgr,
		DNS:              handler,
		LocalDNS:         localDNS,
		Discoverer:       discoverer,
		EncryptedDNS:     encMgr,
		Alerts:           alertMgr,
		DefaultUpstreams:  defaultUps,
		DefaultRetainDays: *listDays,
		Cache:             cache,
		Hub:               hub,
		Ext:               extRT,
		UI:                ui,
		Token:            tok,
		SyncToken:        strings.TrimSpace(*syncToken),
		MetricsPublic:    *metricsPublic,
		Pprof:            *enablePprof,
		AllowedHosts:     extraHosts,
		Ready:            ready.Load,
		LogDropped:       logDropped.Load,
		OnPolicyBump:     func(rev int64) { lastLocalPolicyRev.Store(rev) },
		Syncer:           syncer,
		ID:               serverID,
		Name:             *name,
		Mode:             effectiveMode,
		DNSPort:          dnsPort,
		DoHPort:          dohPort,
		EnrollMode:       *enroll,
		IsDev:            *debugMode,
	}
	httpSrv := &http.Server{
		Addr:              *httpAddr,
		Handler:           apiSrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second, // no WriteTimeout: SSE is long-lived
	}
	if *enablePprof {
		log.Printf("pprof: enabled at http://%s/debug/pprof/ (admin auth enforced)", *httpAddr)
	}
	go func() {
		log.Printf("dashboard on http://%s (mode=%s)", *httpAddr, effectiveMode)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("http: %v", err)
			stop()
		}
	}()

	<-ctx.Done()
	ready.Store(false)
	log.Println("shutting down")
	// Restore the network FIRST so the user never loses DNS.
	if *manageDNS {
		if err := sysdns.Restore(*dataDir); err != nil {
			log.Printf("sysdns restore: %v", err)
		}
	}
	if *usePF {
		sysdns.DisablePF()
	}
	sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(sctx)
	encMgr.Shutdown()
	srv.Shutdown()
}

func resolveMode(rawMode, httpAddr string, advertise bool, pfLanIf string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(rawMode)) {
	case "standalone":
		return "standalone", nil
	case "server":
		return "server", nil
	case "", "auto":
		host, _, err := net.SplitHostPort(httpAddr)
		if err != nil {
			host = httpAddr
		}
		if isLoopback(host) && !advertise && strings.TrimSpace(pfLanIf) == "" {
			return "standalone", nil
		}
		return "server", nil
	default:
		return "", fmt.Errorf("invalid -mode %q: must be auto, standalone, or server", rawMode)
	}
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func lookupEnv(k string) string {
	return os.Getenv(k)
}

func env(k, def string) string {
	if v := lookupEnv(k); v != "" {
		return v
	}
	return def
}

func envBool(k string) bool {
	return envBoolOr(k, false)
}

func envBoolOr(k string, def bool) bool {
	v := strings.TrimSpace(strings.ToLower(lookupEnv(k)))
	if v == "" {
		return def
	}
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

func defaultDataDir() string {
	if runtime.GOOS == "darwin" {
		return "/Library/Application Support/BlockerD"
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(os.Getenv("ProgramData"), "BlockerD")
	}
	return "/var/lib/blockerd"
}

func envInt(k string) int {
	n, _ := strconv.Atoi(lookupEnv(k))
	return n
}

func envIntOr(k string, def int) int {
	if n, err := strconv.Atoi(lookupEnv(k)); err == nil && n > 0 {
		return n
	}
	return def
}

func envIntNonNegOr(k string, def int) int {
	s := strings.TrimSpace(lookupEnv(k))
	if s == "" {
		return def
	}
	if n, err := strconv.Atoi(s); err == nil && n >= 0 {
		return n
	}
	return def
}

func envDuration(k string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(lookupEnv(k)); err == nil && d >= 0 {
		return d
	}
	return def
}

// applyConfig sets every flag that was not given on the command line from
// config.json. Keys are flag names. Empty strings and nulls are ignored.
// Arrays are joined with commas (e.g. "upstream"). Returns the set of keys applied.
func applyConfig(path string) map[string]bool {
	applied := map[string]bool{}
	if path == "" {
		return applied
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		b, err = writeDefaultConfig(path)
	}
	if err != nil {
		log.Printf("config: %v (using defaults)", err)
		return applied
	}

	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		log.Fatalf("config: invalid JSON in %s: %v", path, err)
	}
	explicit := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { explicit[f.Name] = true })

	for k, v := range raw {
		if k == "config" || strings.HasPrefix(k, "_") {
			continue
		}
		if flag.Lookup(k) == nil {
			log.Printf("config: unknown key %q ignored", k)
			continue
		}
		if explicit[k] {
			continue // CLI wins
		}
		var s string
		switch t := v.(type) {
		case string:
			s = t
		case bool:
			s = strconv.FormatBool(t)
		case float64:
			s = strconv.FormatFloat(t, 'f', -1, 64)
		case []any:
			parts := make([]string, 0, len(t))
			for _, e := range t {
				if str, ok := e.(string); ok {
					parts = append(parts, str)
				}
			}
			s = strings.Join(parts, ",")
		}
		if s == "" {
			continue
		}
		if err := flag.Set(k, s); err != nil {
			log.Fatalf("config: bad value for %q: %v", k, err)
		}
		applied[k] = true
	}
	return applied
}

func writeDefaultConfig(path string) ([]byte, error) {
	enablePF := runtime.GOOS == "darwin" && os.Geteuid() == 0
	def, _ := json.MarshalIndent(map[string]any{
		"mode":     "standalone",
		"dns":      "127.0.0.1:5300",
		"http":     "127.0.0.1:8553",
		"data":     filepath.Dir(path),
		"upstream": []string{"1.1.1.1:53", "9.9.9.9:53"},
		"pf":       enablePF,
		"pf-port":  5300,
		"sysdns":   false,
	}, "", "  ")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, def, 0o600); err != nil {
		return nil, err
	}
	return def, nil
}
