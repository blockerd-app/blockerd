//go:build linux || windows || darwin

package sysdns

import (
	"io"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// cmdRecord is one external command the code under test tried to run.
type cmdRecord struct {
	name  string
	args  []string
	line  string   // name + args, space separated
	stdin string   // what was piped in
	env   []string // extra environment, when withEnv was used
}

type fakeRunner struct {
	mu      sync.Mutex
	calls   []cmdRecord
	handler func(cmdRecord) (string, error)
}

// useFakeRunner replaces run() so nothing real is executed. The handler returns
// the "output" for each command; a nil handler answers everything with success.
func useFakeRunner(t *testing.T, h func(cmdRecord) (string, error)) *fakeRunner {
	t.Helper()
	f := &fakeRunner{handler: h}
	old := run
	t.Cleanup(func() { run = old })
	run = func(_ time.Duration, name string, args []string, opts ...cmdOpt) (string, error) {
		c := &exec.Cmd{}
		for _, o := range opts {
			o(c)
		}
		rec := cmdRecord{name: name, args: args, line: strings.TrimSpace(name + " " + strings.Join(args, " "))}
		if c.Stdin != nil {
			b, _ := io.ReadAll(c.Stdin)
			rec.stdin = string(b)
		}
		rec.env = c.Env
		f.mu.Lock()
		f.calls = append(f.calls, rec)
		f.mu.Unlock()
		if f.handler == nil {
			return "", nil
		}
		return f.handler(rec)
	}
	return f
}

func (f *fakeRunner) lines() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	l := make([]string, 0, len(f.calls))
	for _, c := range f.calls {
		l = append(l, c.line)
	}
	return l
}

func (f *fakeRunner) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeRunner) last() cmdRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[len(f.calls)-1]
}

func (f *fakeRunner) clear() {
	f.mu.Lock()
	f.calls = nil
	f.mu.Unlock()
}

func hasEnv(env []string, kv string) bool {
	for _, e := range env {
		if e == kv {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
