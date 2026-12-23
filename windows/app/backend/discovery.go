package backend

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/grandcat/zeroconf"
)

// Discovery browses _blocker._tcp over mDNS and resolves each instance to an
// http://ip:port address. Port of Discovery.swift; uses the same zeroconf
// library blockerd itself uses to advertise, just in client (Browse) mode.
type Discovery struct {
	mu       sync.Mutex
	cancel   context.CancelFunc
	found    map[string]FoundServer
	onChange func([]FoundServer)
}

func NewDiscovery(onChange func([]FoundServer)) *Discovery {
	return &Discovery{found: map[string]FoundServer{}, onChange: onChange}
}

// Start begins (or restarts) browsing.
func (d *Discovery) Start() {
	d.Stop()
	ctx, cancel := context.WithCancel(context.Background())
	d.mu.Lock()
	d.cancel = cancel
	d.mu.Unlock()

	resolver, err := zeroconf.NewResolver(nil)
	if err != nil {
		return
	}
	entries := make(chan *zeroconf.ServiceEntry, 16)
	go func() {
		for entry := range entries {
			d.handle(entry)
		}
	}()
	go func() {
		_ = resolver.Browse(ctx, "_blocker._tcp", "local.", entries)
		<-ctx.Done()
	}()
}

// Restart clears previously found servers and starts browsing again.
func (d *Discovery) Restart() {
	d.mu.Lock()
	d.found = map[string]FoundServer{}
	d.mu.Unlock()
	d.publish()
	d.Start()
}

// Stop cancels the browse.
func (d *Discovery) Stop() {
	d.mu.Lock()
	cancel := d.cancel
	d.cancel = nil
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (d *Discovery) handle(entry *zeroconf.ServiceEntry) {
	if len(entry.AddrIPv4) == 0 || entry.Port == 0 {
		return
	}
	api := fmt.Sprintf("http://%s:%d", entry.AddrIPv4[0].String(), entry.Port)
	d.mu.Lock()
	d.found[entry.Instance] = FoundServer{Name: entry.Instance, API: api}
	d.mu.Unlock()
	d.publish()
}

func (d *Discovery) publish() {
	d.mu.Lock()
	list := make([]FoundServer, 0, len(d.found))
	for _, f := range d.found {
		list = append(list, f)
	}
	d.mu.Unlock()
	if d.onChange != nil {
		d.onChange(list)
	}
}

// browseOnce is a convenience helper the state machine can poll periodically
// instead of (or alongside) keeping a long-lived browse session open; mirrors
// scanNetwork()'s expectation of a bounded-time rescan.
func browseOnce(timeout time.Duration) []FoundServer {
	resolver, err := zeroconf.NewResolver(nil)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	entries := make(chan *zeroconf.ServiceEntry, 16)
	var out []FoundServer
	done := make(chan struct{})
	go func() {
		defer close(done)
		for entry := range entries {
			if len(entry.AddrIPv4) == 0 || entry.Port == 0 {
				continue
			}
			out = append(out, FoundServer{
				Name: entry.Instance,
				API:  fmt.Sprintf("http://%s:%d", entry.AddrIPv4[0].String(), entry.Port),
			})
		}
	}()
	_ = resolver.Browse(ctx, "_blocker._tcp", "local.", entries)
	<-ctx.Done()
	close(entries)
	<-done
	return out
}
