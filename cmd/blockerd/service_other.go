//go:build !windows

package main

// platformMain handles OS-specific entry points (e.g. running under the Windows
// Service Control Manager). It returns false everywhere except Windows, so main()
// falls through to the normal foreground run.
func platformMain() bool { return false }
