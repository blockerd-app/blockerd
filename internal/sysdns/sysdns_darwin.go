package sysdns

import (
	"fmt"
	"strings"
)

// macOS backend: networksetup.

func services() ([]string, error) {
	o, err := out("networksetup", "-listallnetworkservices")
	if err != nil {
		return nil, err
	}
	var svcs []string
	for i, l := range strings.Split(o, "\n") {
		l = strings.TrimSpace(l)
		if i == 0 || l == "" || strings.HasPrefix(l, "*") { // header / disabled
			continue
		}
		svcs = append(svcs, l)
	}
	return svcs, nil
}

func current(svc string) ([]string, error) {
	o, err := out("networksetup", "-getdnsservers", svc)
	if err != nil {
		return nil, err
	}
	s := strings.TrimSpace(o)
	if strings.Contains(s, "aren't any") {
		return nil, nil
	}
	return strings.Fields(s), nil
}

func set(svc string, servers []string) error {
	args := append([]string{"-setdnsservers", svc}, servers...)
	if len(servers) == 0 {
		args = append(args, "Empty")
	}
	if _, err := out("networksetup", args...); err != nil {
		return fmt.Errorf("networksetup %s: %w", svc, err)
	}
	return nil
}

func flush() {
	_, _ = out("dscacheutil", "-flushcache")
	_, _ = out("killall", "-HUP", "mDNSResponder")
}

// PrimaryService returns the network service carrying the default route.
func PrimaryService() (string, error) {
	o, err := out("route", "-n", "get", "default")
	if err != nil {
		return "", err
	}
	iface := ""
	for _, l := range strings.Split(o, "\n") {
		if f := strings.Fields(l); len(f) == 2 && f[0] == "interface:" {
			iface = f[1]
		}
	}
	hp, err := out("networksetup", "-listallhardwareports")
	if err != nil {
		return "", err
	}
	port := ""
	for _, l := range strings.Split(hp, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "Hardware Port:") {
			port = strings.TrimSpace(strings.TrimPrefix(l, "Hardware Port:"))
		}
		if f := strings.Fields(l); len(f) == 2 && f[0] == "Device:" && f[1] == iface && port != "" {
			return port, nil
		}
	}
	return "", fmt.Errorf("no network service for interface %q", iface)
}
