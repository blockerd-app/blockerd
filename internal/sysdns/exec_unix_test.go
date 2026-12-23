//go:build linux || darwin

package sysdns

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// These run real (harmless) commands to prove the runner itself behaves.

func TestRealRunReturnsOutput(t *testing.T) {
	o, err := realRun(5*time.Second, "sh", []string{"-c", "printf hello"})
	if err != nil || o != "hello" {
		t.Errorf("got %q, %v", o, err)
	}
}

func TestRealRunErrorCarriesStderr(t *testing.T) {
	_, err := realRun(5*time.Second, "sh", []string{"-c", "echo broken >&2; exit 3"})
	if err == nil || !strings.Contains(err.Error(), "broken") || !strings.Contains(err.Error(), "exit status 3") {
		t.Errorf("err = %v", err)
	}
}

func TestRealRunFallsBackToStdoutForTheMessage(t *testing.T) {
	// networksetup prints its errors on stdout
	o, err := realRun(5*time.Second, "sh", []string{"-c", "echo '** Error: bad parameters'; exit 1"})
	if err == nil || !strings.Contains(err.Error(), "bad parameters") {
		t.Errorf("err = %v", err)
	}
	if !strings.Contains(o, "bad parameters") {
		t.Errorf("stdout = %q", o)
	}
}

func TestRealRunTimesOutInsteadOfHanging(t *testing.T) {
	start := time.Now()
	_, err := realRun(150*time.Millisecond, "sleep", []string{"10"})
	if err == nil {
		t.Fatal("want a timeout error")
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("took %v, the timeout did not work", time.Since(start))
	}
}

func TestRealRunOptionsAndMissingCommand(t *testing.T) {
	o, err := realRun(5*time.Second, "sh", []string{"-c", `printf %s "$BLK_TEST"`}, withTestEnv("BLK_TEST=yes"))
	if err != nil || o != "yes" {
		t.Errorf("env: got %q, %v", o, err)
	}
	if _, err := realRun(time.Second, "definitely-not-a-command-xyz", nil); err == nil {
		t.Error("a missing command must be an error")
	}
	if _, err := out("sh", "-c", "exit 0"); err != nil {
		t.Errorf("out: %v", err)
	}
}

func TestOutUsesTheDefaultTimeout(t *testing.T) {
	var got time.Duration
	old := run
	t.Cleanup(func() { run = old })
	run = func(d time.Duration, _ string, _ []string, _ ...cmdOpt) (string, error) { got = d; return "", nil }
	_, _ = out("x")
	if got != 8*time.Second {
		t.Errorf("timeout = %v, want 8s", got)
	}
}

func withTestEnv(kv ...string) cmdOpt {
	return func(c *exec.Cmd) { c.Env = append(os.Environ(), kv...) }
}
