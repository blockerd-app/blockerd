package dns

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/blockerd-app/blockerd/internal/pqtls"
	mdns "github.com/miekg/dns"
)

// IsDoHUpstream reports whether an -upstream entry is a DNS-over-HTTPS URL
// (as opposed to a plain "ip:port" resolver dialed over UDP/TCP).
func IsDoHUpstream(up string) bool {
	return strings.HasPrefix(up, "https://") || strings.HasPrefix(up, "http://")
}

var (
	dohClientMu      sync.RWMutex
	dohClient        *http.Client
	dohClientMode    = pqtls.ModeHybrid
	upstreamPQCTrack pqtls.Tracker
)

func newDoHHTTPClient(mode string) *http.Client {
	return &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			ForceAttemptHTTP2:   true,
			MaxIdleConns:        256,
			MaxIdleConnsPerHost: 64,
			IdleConnTimeout:     90 * time.Second,
			TLSClientConfig:     pqtls.ClientConfig(mode),
			DialContext: (&net.Dialer{
				Timeout:   5 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
		},
	}
}

// SetUpstreamPQMode updates the post-quantum TLS mode used for outbound DoH upstream resolvers.
func SetUpstreamPQMode(mode string) {
	norm, err := pqtls.NormalizeMode(mode)
	if err != nil {
		norm = pqtls.ModeHybrid
	}
	dohClientMu.Lock()
	if dohClientMode != norm || dohClient == nil {
		dohClientMode = norm
		dohClient = newDoHHTTPClient(norm)
	}
	dohClientMu.Unlock()
}

// UpstreamPQCStats returns live TLS key-exchange telemetry for outbound DoH upstreams.
func UpstreamPQCStats() pqtls.HandshakeStats {
	return upstreamPQCTrack.Snapshot()
}

func getDoHClient() *http.Client {
	dohClientMu.RLock()
	c := dohClient
	dohClientMu.RUnlock()
	if c != nil {
		return c
	}
	dohClientMu.Lock()
	defer dohClientMu.Unlock()
	if dohClient == nil {
		dohClient = newDoHHTTPClient(dohClientMode)
	}
	return dohClient
}

// askDoH sends r to a DoH upstream URL (RFC 8484 POST) and returns the parsed
// response. Mirrors mdns.Client.Exchange's contract: a non-nil error always
// pairs with a nil resp.
func (h *Handler) askDoH(r *mdns.Msg, up string) (*mdns.Msg, error) {
	wire, err := r.Pack()
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, up, bytes.NewReader(wire))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")

	resp, err := getDoHClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.TLS != nil {
		upstreamPQCTrack.Record(*resp.TLS)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("doh upstream %s: status %d", up, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, dohMaxBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > dohMaxBody {
		return nil, fmt.Errorf("doh upstream %s: response too large", up)
	}

	m := new(mdns.Msg)
	if err := m.Unpack(body); err != nil {
		return nil, err
	}
	return m, nil
}
