//go:build linux || windows || darwin

package sysdns

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Used by the macOS, Linux and Windows backends.
// Every external command gets a hard timeout so a hung tool can never
// block the daemon or its shutdown path.

type cmdOpt func(*exec.Cmd)

// hideWindow is replaced on Windows so child processes don't flash a console.
var hideWindow = func(*exec.Cmd) {}

// run is a variable so tests can replace it with a fake.
var run = realRun

func realRun(timeout time.Duration, name string, args []string, opts ...cmdOpt) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	for _, o := range opts {
		o(cmd)
	}
	hideWindow(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(string(out)) // networksetup reports errors on stdout
		}
		return string(out), fmt.Errorf("%s %s: %v: %s", name, strings.Join(args, " "), err, msg)
	}
	return string(out), nil
}

// out runs a command with the default 8 second timeout.
func out(name string, args ...string) (string, error) {
	return run(8*time.Second, name, args)
}
