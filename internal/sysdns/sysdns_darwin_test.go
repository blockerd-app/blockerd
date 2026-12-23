package sysdns

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestDarwinServicesSkipsHeaderAndDisabled(t *testing.T) {
	useFakeRunner(t, func(cmdRecord) (string, error) {
		return "An asterisk (*) denotes that a network service is disabled.\nWi-Fi\n*Thunderbolt Bridge\nUSB 10/100/1000 LAN\n\n", nil
	})
	got, err := services()
	if want := []string{"Wi-Fi", "USB 10/100/1000 LAN"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("services = %v, %v, want %v", got, err, want)
	}
	useFakeRunner(t, func(cmdRecord) (string, error) { return "", errors.New("boom") })
	if _, err := services(); err == nil {
		t.Error("want the error")
	}
}

func TestDarwinCurrent(t *testing.T) {
	f := useFakeRunner(t, func(cmdRecord) (string, error) { return "1.1.1.1\n8.8.8.8\n", nil })
	got, err := current("Wi-Fi")
	if err != nil || !reflect.DeepEqual(got, []string{"1.1.1.1", "8.8.8.8"}) {
		t.Errorf("current = %v, %v", got, err)
	}
	if want := "networksetup -getdnsservers Wi-Fi"; f.last().line != want {
		t.Errorf("command = %q", f.last().line)
	}

	useFakeRunner(t, func(cmdRecord) (string, error) { return "There aren't any DNS Servers set on Wi-Fi.\n", nil })
	if got, err := current("Wi-Fi"); err != nil || len(got) != 0 {
		t.Errorf("automatic = %v, %v", got, err)
	}
	useFakeRunner(t, func(cmdRecord) (string, error) { return "", errors.New("boom") })
	if _, err := current("Wi-Fi"); err == nil {
		t.Error("want the error")
	}
}

func TestDarwinSet(t *testing.T) {
	f := useFakeRunner(t, nil)
	if err := set("USB 10/100 LAN", []string{local}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"-setdnsservers", "USB 10/100 LAN", "127.0.0.1"}; !reflect.DeepEqual(f.last().args, want) {
		t.Errorf("args = %q", f.last().args)
	}
	if err := set("Wi-Fi", nil); err != nil {
		t.Fatal(err)
	}
	if want := []string{"-setdnsservers", "Wi-Fi", "Empty"}; !reflect.DeepEqual(f.last().args, want) {
		t.Errorf("automatic must pass Empty, args = %q", f.last().args)
	}
	useFakeRunner(t, func(cmdRecord) (string, error) { return "", errors.New("** Error: bad parameters") })
	err := set("Wi-Fi", []string{local})
	if err == nil || !strings.Contains(err.Error(), "Wi-Fi") || !strings.Contains(err.Error(), "bad parameters") {
		t.Errorf("err = %v", err)
	}
}

func TestDarwinFlush(t *testing.T) {
	f := useFakeRunner(t, func(cmdRecord) (string, error) { return "", errors.New("ignored") })
	flush() // failures must not matter
	want := []string{"dscacheutil -flushcache", "killall -HUP mDNSResponder"}
	if got := f.lines(); !reflect.DeepEqual(got, want) {
		t.Errorf("commands = %q", got)
	}
}

const hardwarePorts = `
Hardware Port: Ethernet
Device: en6
Ethernet Address: aa:bb:cc:dd:ee:01

Hardware Port: Wi-Fi
Device: en0
Ethernet Address: aa:bb:cc:dd:ee:02

VLAN Configurations
===================
`

func TestDarwinPrimaryService(t *testing.T) {
	route := func(iface string) func(cmdRecord) (string, error) {
		return func(c cmdRecord) (string, error) {
			if c.name == "route" {
				return "   route to: default\ndestination: default\n       mask: default\n    gateway: 192.168.1.1\n  interface: " + iface + "\n", nil
			}
			return hardwarePorts, nil
		}
	}
	useFakeRunner(t, route("en0"))
	if got, err := PrimaryService(); err != nil || got != "Wi-Fi" {
		t.Errorf("PrimaryService = %q, %v", got, err)
	}
	useFakeRunner(t, route("en6"))
	if got, _ := PrimaryService(); got != "Ethernet" {
		t.Errorf("PrimaryService = %q", got)
	}
	useFakeRunner(t, route("utun3")) // a VPN tunnel has no hardware port
	if _, err := PrimaryService(); err == nil {
		t.Error("want an error for an interface without a service")
	}
	useFakeRunner(t, func(cmdRecord) (string, error) { return "", errors.New("no route") })
	if _, err := PrimaryService(); err == nil {
		t.Error("want the error")
	}
	useFakeRunner(t, func(c cmdRecord) (string, error) {
		if c.name == "route" {
			return "  interface: en0\n", nil
		}
		return "", errors.New("networksetup failed")
	})
	if _, err := PrimaryService(); err == nil {
		t.Error("want the hardware ports error")
	}
}
