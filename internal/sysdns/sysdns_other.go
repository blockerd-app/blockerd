//go:build !darwin && !linux && !windows

package sysdns

import "errors"

// Other systems (BSD, ...): the package builds, but DNS setup is not supported.

var errUnsupported = errors.New("sysdns: automatic DNS setup is not supported on this operating system")

func services() ([]string, error)      { return nil, errUnsupported }
func current(string) ([]string, error) { return nil, errUnsupported }
func set(string, []string) error       { return errUnsupported }
func flush()                           {}
func PrimaryService() (string, error)  { return "", errUnsupported }
func EnablePF(int, string) error       { return errUnsupported }
func DisablePF() error                 { return nil }
func PFRuleActive(int) bool            { return false }
