//go:build darwin

package sysdns

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func waitForDomain(t *testing.T, dc *DomainCache, name string, want []string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got := dc.Lookup(name); reflect.DeepEqual(got, want) {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for Lookup(%q) = %v, got %v", name, want, dc.Lookup(name))
}

func TestWatchResolverDirLiveUpdates(t *testing.T) {
	dir := t.TempDir()
	oldDir := resolverDir
	resolverDir = dir
	t.Cleanup(func() { resolverDir = oldDir })

	// Stub scutil so tests only exercise /etc/resolver dir watching.
	useFakeRunner(t, func(cmdRecord) (string, error) { return "", nil })

	changedCh := make(chan string, 16)
	// Long TTL proves every update comes from kqueue, not TTL expiry.
	dc := NewDomainCache(time.Hour, nil, func(dom string) {
		changedCh <- dom
	})
	dc.Refresh()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		watchResolverDir(ctx, dir, 20*time.Millisecond, 0, false, func() { dc.Refresh() })
	}()
	// Give watcher a moment to register initial kqueue vnode.
	time.Sleep(40 * time.Millisecond)

	// 1. VPN connects and writes /etc/resolver/corp.example.com
	corpFile := filepath.Join(dir, "corp.example.com")
	if err := os.WriteFile(corpFile, []byte("nameserver 10.9.9.9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitForDomain(t, dc, "git.corp.example.com", []string{"10.9.9.9:53"})

	// 2. More specific subdomain file added with 127.0.0.5
	gwFile := filepath.Join(dir, "gateway.corp.example.com")
	if err := os.WriteFile(gwFile, []byte("nameserver 127.0.0.5\nflags a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitForDomain(t, dc, "gateway.corp.example.com", []string{"127.0.0.5:53"})

	// 3. In-place edit of existing file updates its nameserver immediately
	f, err := os.OpenFile(corpFile, os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("nameserver 10.9.9.10\n")
	_ = f.Close()
	waitForDomain(t, dc, "git.corp.example.com", []string{"10.9.9.10:53"})

	// 4. Atomic rename replacement updates nameserver immediately
	tmp := filepath.Join(dir, ".corp.tmp")
	if err := os.WriteFile(tmp, []byte("nameserver 10.9.9.11\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, corpFile); err != nil {
		t.Fatal(err)
	}
	waitForDomain(t, dc, "git.corp.example.com", []string{"10.9.9.11:53"})

	// 5. VPN disconnects and removes resolver files
	if err := os.Remove(gwFile); err != nil {
		t.Fatal(err)
	}
	waitForDomain(t, dc, "gateway.corp.example.com", []string{"10.9.9.11:53"})

	if err := os.Remove(corpFile); err != nil {
		t.Fatal(err)
	}
	waitForDomain(t, dc, "git.corp.example.com", nil)

	// Verify onChange notifications were emitted
	select {
	case <-changedCh:
	default:
		t.Error("expected onChange notifications to be fired")
	}

	// 6. Cancellation exits watcher promptly
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("watcher did not exit after context cancellation")
	}
}

func TestWatchResolverDirCreatedLater(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "resolver") // does not exist yet
	oldDir := resolverDir
	resolverDir = dir
	t.Cleanup(func() { resolverDir = oldDir })

	useFakeRunner(t, func(cmdRecord) (string, error) { return "", nil })

	dc := NewDomainCache(time.Hour, nil, nil)
	dc.Refresh()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		watchResolverDir(ctx, dir, 20*time.Millisecond, 0, false, func() { dc.Refresh() })
	}()
	time.Sleep(40 * time.Millisecond)

	// VPN creates /etc/resolver and writes a domain file
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "wg.internal"), []byte("nameserver 10.200.0.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitForDomain(t, dc, "db.wg.internal", []string{"10.200.0.1:53"})

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("watcher did not exit after context cancellation")
	}
}
