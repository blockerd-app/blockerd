package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/blockerd-app/blockerd/internal/localdns"
)

var defaultCachedDomains = []string{
	"example.com", "cloudflare.com", "github.com", "apple.com", "google.com",
	"wikipedia.org", "mozilla.org", "golang.org", "npmjs.org", "docker.io",
	"fastly.net", "akamai.net", "gstatic.com", "cloudfront.net", "amazonaws.com",
	"microsoft.com", "ubuntu.com", "debian.org", "kernel.org", "python.org",
}

var defaultBlockedDomains = []string{
	"doubleclick.net", "adservice.google.com", "pagead2.googlesyndication.com",
	"googleadservices.com", "ads.facebook.com", "analytics.tiktok.com",
	"telemetry.microsoft.com", "1.stg.amusedlotus.com", "2.stg.amusedlotus.com",
	"metrics.icloud.com", "ads.yahoo.com", "ad.doubleclick.net",
}

type runStats struct {
	concurrency int
	elapsed     time.Duration
	total       uint64
	ok          uint64
	blocked     uint64
	nxdomain    uint64
	servfail    uint64
	errors      uint64
	lats        []time.Duration
}

func (s runStats) qps() float64 {
	if s.elapsed <= 0 {
		return 0
	}
	return float64(s.total) / s.elapsed.Seconds()
}

func (s runStats) pct(p float64) time.Duration {
	if len(s.lats) == 0 {
		return 0
	}
	idx := int(float64(len(s.lats)-1) * p)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(s.lats) {
		idx = len(s.lats) - 1
	}
	return s.lats[idx]
}

func (s runStats) avg() time.Duration {
	if len(s.lats) == 0 {
		return 0
	}
	var sum int64
	for _, d := range s.lats {
		sum += d.Nanoseconds()
	}
	return time.Duration(sum / int64(len(s.lats)))
}

func main() {
	var (
		target      = flag.String("target", "127.0.0.1:5300", "DNS server address (host:port) or DoH URL (https://.../dns-query)")
		proto       = flag.String("proto", "udp", "protocol: udp | tcp | doh")
		concurrency = flag.Int("c", 32, "concurrent worker goroutines")
		duration    = flag.Duration("d", 10*time.Second, "benchmark duration per stage")
		mode        = flag.String("mode", "mixed", "query mix: mixed | cached | blocked | unique")
		rate        = flag.Int("rate", 0, "optional global QPS limit (0 = unlimited)")
		timeout     = flag.Duration("timeout", 2*time.Second, "per-query timeout")
		ramp        = flag.Bool("ramp", false, "ramp concurrency (1, 4, 8, 16, 32, 64, 128) to find peak sustainable QPS")
		insecure    = flag.Bool("insecure", false, "skip TLS verification for DoH")
		domainsCSV  = flag.String("domains", "", "optional comma-separated custom domain list")
	)
	flag.Parse()

	p := strings.ToLower(strings.TrimSpace(*proto))
	if strings.HasPrefix(*target, "https://") || strings.HasPrefix(*target, "http://") {
		p = "doh"
	}
	if p != "udp" && p != "tcp" && p != "doh" {
		fmt.Fprintf(os.Stderr, "unsupported -proto %q (use udp, tcp, or doh)\n", *proto)
		os.Exit(2)
	}

	resolvedTarget := *target
	if p != "doh" {
		resolvedTarget = resolveTargetAddr(*target)
	}

	var customDomains []string
	if strings.TrimSpace(*domainsCSV) != "" {
		for _, d := range strings.Split(*domainsCSV, ",") {
			d = strings.TrimSpace(d)
			if d != "" {
				customDomains = append(customDomains, d)
			}
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Warm up cached domains first when benchmarking cached/mixed mode so cache-hit QPS is accurate.
	if *mode == "cached" || *mode == "mixed" {
		warmList := defaultCachedDomains
		if len(customDomains) > 0 {
			warmList = customDomains
		}
		warmup(ctx, resolvedTarget, p, *timeout, *insecure, warmList)
	}

	fmt.Printf("Blocker DNS Load Benchmark\n")
	fmt.Printf("  Target:   %s", *target)
	if resolvedTarget != *target {
		fmt.Printf(" (%s)", resolvedTarget)
	}
	fmt.Printf("\n  Protocol: %s | Mode: %s | Timeout: %s", strings.ToUpper(p), *mode, *timeout)
	if *rate > 0 {
		fmt.Printf(" | Rate cap: %d QPS", *rate)
	}
	fmt.Printf("\n\n")

	if *ramp {
		steps := []int{1, 4, 8, 16, 32, 64, 128}
		stageDur := *duration
		if stageDur == 10*time.Second {
			stageDur = 3 * time.Second
		}
		fmt.Printf("%-6s %10s %10s %8s %9s %9s %9s %9s\n",
			"CONC", "QPS", "QUERIES", "ERR%", "AVG", "P50", "P95", "P99")
		fmt.Println(strings.Repeat("-", 78))
		var best runStats
		for _, c := range steps {
			if ctx.Err() != nil {
				break
			}
			st := runStage(ctx, resolvedTarget, p, c, stageDur, *mode, *rate, *timeout, *insecure, customDomains)
			errPct := 0.0
			if st.total > 0 {
				errPct = float64(st.errors) * 100 / float64(st.total)
			}
			fmt.Printf("%-6d %10.0f %10d %7.2f%% %9s %9s %9s %9s\n",
				st.concurrency, st.qps(), st.total, errPct,
				fmtDur(st.avg()), fmtDur(st.pct(0.50)), fmtDur(st.pct(0.95)), fmtDur(st.pct(0.99)))
			if errPct < 1.0 && st.qps() > best.qps() {
				best = st
			}
		}
		if best.total > 0 {
			fmt.Printf("\nPeak sustainable throughput (<1%% errors): %.0f QPS at concurrency=%d (p50=%s, p99=%s)\n",
				best.qps(), best.concurrency, fmtDur(best.pct(0.50)), fmtDur(best.pct(0.99)))
		}
		return
	}

	st := runStage(ctx, resolvedTarget, p, *concurrency, *duration, *mode, *rate, *timeout, *insecure, customDomains)
	printDetailed(st)
}

func resolveTargetAddr(raw string) string {
	host, port, err := net.SplitHostPort(raw)
	if err != nil {
		// Default DNS port 53 if omitted
		host = raw
		port = "53"
	}
	if net.ParseIP(host) != nil {
		return net.JoinHostPort(host, port)
	}
	if strings.HasSuffix(strings.ToLower(strings.TrimSuffix(host, ".")), ".local") {
		if ips := localdns.LookupMDNS(context.Background(), host, 2*time.Second); len(ips) > 0 {
			return net.JoinHostPort(ips[0].String(), port)
		}
	}
	if ips, err := net.LookupIP(host); err == nil && len(ips) > 0 {
		for _, ip := range ips {
			if ip4 := ip.To4(); ip4 != nil {
				return net.JoinHostPort(ip4.String(), port)
			}
		}
		return net.JoinHostPort(ips[0].String(), port)
	}
	return net.JoinHostPort(host, port)
}

func warmup(ctx context.Context, target, proto string, timeout time.Duration, insecure bool, domains []string) {
	httpClient := newDoHClient(timeout, insecure)
	dnsClient := &mdns.Client{Net: proto, Timeout: timeout}
	for _, d := range domains {
		if ctx.Err() != nil {
			return
		}
		q := new(mdns.Msg)
		q.SetQuestion(mdns.Fqdn(d), mdns.TypeA)
		if proto == "doh" {
			_, _ = exchangeDoH(ctx, httpClient, target, q)
		} else {
			_, _, _ = dnsClient.ExchangeContext(ctx, q, target)
		}
	}
}

func runStage(parent context.Context, target, proto string, concurrency int, dur time.Duration, mode string, rate int, timeout time.Duration, insecure bool, custom []string) runStats {
	ctx, cancel := context.WithTimeout(parent, dur)
	defer cancel()

	var (
		total    atomic.Uint64
		okCnt    atomic.Uint64
		blkCnt   atomic.Uint64
		nxdCnt   atomic.Uint64
		sfCnt    atomic.Uint64
		errCnt   atomic.Uint64
		seq      atomic.Uint64
		latMu    sync.Mutex
		allLats  = make([]time.Duration, 0, 16384)
		rateTick *time.Ticker
	)

	var rateCh <-chan time.Time
	if rate > 0 {
		interval := time.Second / time.Duration(rate)
		if interval < time.Microsecond {
			interval = time.Microsecond
		}
		rateTick = time.NewTicker(interval)
		defer rateTick.Stop()
		rateCh = rateTick.C
	}

	httpClient := newDoHClient(timeout, insecure)

	start := time.Now()
	var wg sync.WaitGroup
	wg.Add(concurrency)
	for w := 0; w < concurrency; w++ {
		go func(workerID int) {
			defer wg.Done()
			localLats := make([]time.Duration, 0, 4096)

			var (
				client = &mdns.Client{Net: proto, Timeout: timeout}
				conn   *mdns.Conn
			)
			reconnect := func() error {
				if conn != nil {
					_ = conn.Close()
					conn = nil
				}
				c, err := client.Dial(target)
				if err != nil {
					return err
				}
				conn = c
				return nil
			}
			if proto == "udp" || proto == "tcp" {
				_ = reconnect()
				defer func() {
					if conn != nil {
						_ = conn.Close()
					}
				}()
			}

			for {
				if rateCh != nil {
					select {
					case <-ctx.Done():
						goto done
					case <-rateCh:
					}
				} else if ctx.Err() != nil {
					goto done
				}

				n := seq.Add(1)
				domain := pickDomain(mode, n, custom)
				req := new(mdns.Msg)
				req.SetQuestion(mdns.Fqdn(domain), mdns.TypeA)

				t0 := time.Now()
				var (
					resp *mdns.Msg
					err  error
				)
				if proto == "doh" {
					resp, err = exchangeDoH(ctx, httpClient, target, req)
				} else {
					if conn == nil {
						err = reconnect()
					}
					if err == nil {
						resp, _, err = client.ExchangeWithConn(req, conn)
						if err != nil && proto == "tcp" {
							// TCP connection may have been closed by peer; reconnect for next query
							_ = conn.Close()
							conn = nil
						}
					}
				}
				lat := time.Since(t0)

				// Don't count cancellations right at stage shutdown as server errors.
				if err != nil && ctx.Err() != nil {
					goto done
				}

				total.Add(1)
				if err != nil {
					errCnt.Add(1)
					continue
				}
				if len(localLats) < 8192 {
					localLats = append(localLats, lat)
				}
				switch resp.Rcode {
				case mdns.RcodeSuccess:
					okCnt.Add(1)
					if isSinkhole(resp) {
						blkCnt.Add(1)
					}
				case mdns.RcodeNameError:
					nxdCnt.Add(1)
				case mdns.RcodeServerFailure:
					sfCnt.Add(1)
					errCnt.Add(1)
				default:
					okCnt.Add(1)
				}
			}

		done:
			latMu.Lock()
			allLats = append(allLats, localLats...)
			latMu.Unlock()
		}(w)
	}
	wg.Wait()
	elapsed := time.Since(start)

	sort.Slice(allLats, func(i, j int) bool { return allLats[i] < allLats[j] })
	return runStats{
		concurrency: concurrency,
		elapsed:     elapsed,
		total:       total.Load(),
		ok:          okCnt.Load(),
		blocked:     blkCnt.Load(),
		nxdomain:    nxdCnt.Load(),
		servfail:    sfCnt.Load(),
		errors:      errCnt.Load(),
		lats:        allLats,
	}
}

func pickDomain(mode string, n uint64, custom []string) string {
	if len(custom) > 0 {
		return custom[n%uint64(len(custom))]
	}
	switch mode {
	case "cached":
		return defaultCachedDomains[n%uint64(len(defaultCachedDomains))]
	case "blocked":
		return defaultBlockedDomains[n%uint64(len(defaultBlockedDomains))]
	case "unique":
		return fmt.Sprintf("bench-%d.nonexistent.invalid", n)
	default: // mixed: 75% cached, 25% blocked
		if n%4 == 0 {
			return defaultBlockedDomains[(n/4)%uint64(len(defaultBlockedDomains))]
		}
		return defaultCachedDomains[n%uint64(len(defaultCachedDomains))]
	}
}

func isSinkhole(m *mdns.Msg) bool {
	for _, rr := range m.Answer {
		if a, ok := rr.(*mdns.A); ok && a.A.Equal(net.IPv4zero) {
			return true
		}
		if aaaa, ok := rr.(*mdns.AAAA); ok && aaaa.AAAA.Equal(net.IPv6zero) {
			return true
		}
	}
	return false
}

func newDoHClient(timeout time.Duration, insecure bool) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			MaxIdleConns:        256,
			MaxIdleConnsPerHost: 256,
			IdleConnTimeout:     30 * time.Second,
			TLSClientConfig:     &tls.Config{InsecureSkipVerify: insecure},
		},
	}
}

func exchangeDoH(ctx context.Context, c *http.Client, endpoint string, q *mdns.Msg) (*mdns.Msg, error) {
	wire, err := q.Pack()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(wire))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("doh HTTP %d", resp.StatusCode)
	}
	out := new(mdns.Msg)
	if err := out.Unpack(body); err != nil {
		return nil, err
	}
	return out, nil
}

func printDetailed(s runStats) {
	errPct := 0.0
	if s.total > 0 {
		errPct = float64(s.errors) * 100 / float64(s.total)
	}
	fmt.Printf("Results (%s, concurrency=%d)\n", s.elapsed.Round(time.Millisecond), s.concurrency)
	fmt.Printf("  Throughput:   %.0f QPS\n", s.qps())
	fmt.Printf("  Total:        %d  (NOERROR=%d, Blocked=%d, NXDOMAIN=%d, SERVFAIL=%d, Errors=%d [%.2f%%])\n",
		s.total, s.ok, s.blocked, s.nxdomain, s.servfail, s.errors, errPct)
	if len(s.lats) > 0 {
		fmt.Printf("  Latency:      min=%s  avg=%s  p50=%s  p95=%s  p99=%s  max=%s\n",
			fmtDur(s.lats[0]), fmtDur(s.avg()), fmtDur(s.pct(0.50)),
			fmtDur(s.pct(0.95)), fmtDur(s.pct(0.99)), fmtDur(s.lats[len(s.lats)-1]))
	}
}

func fmtDur(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		return fmt.Sprintf("%dµs", d.Microseconds())
	case d < time.Second:
		return fmt.Sprintf("%.2fms", float64(d.Microseconds())/1000.0)
	default:
		return fmt.Sprintf("%.2fs", d.Seconds())
	}
}
