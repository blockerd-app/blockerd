package sysdns

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
)

// Windows backend: PowerShell DnsClient cmdlets. Needs Administrator or SYSTEM.
//
// There is no port redirect on Windows (netsh portproxy handles TCP only), so run
// blockerd with dns "127.0.0.1:53" and leave pf off. Nothing else listens on
// 127.0.0.1:53 unless Internet Connection Sharing is enabled.

func withEnv(kv ...string) cmdOpt {
	return func(c *exec.Cmd) { c.Env = append(os.Environ(), kv...) }
}

func init() {
	hideWindow = func(c *exec.Cmd) {
		c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	}
}

// ps runs a PowerShell script. The script is passed base64-encoded so no quoting
// can break it; values such as adapter names go through environment variables.
func ps(script string, env ...string) (string, error) {
	u := utf16.Encode([]rune("[Console]::OutputEncoding=[System.Text.Encoding]::UTF8\n" + script))
	b := make([]byte, 0, len(u)*2)
	for _, c := range u {
		b = append(b, byte(c), byte(c>>8))
	}
	return run(25*time.Second, "powershell.exe",
		[]string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
			"-EncodedCommand", base64.StdEncoding.EncodeToString(b)},
		withEnv(env...))
}

type winAdapter struct {
	Name   string `json:"Name"`
	Static string `json:"Static"` // statically configured IPv4 DNS; empty = DHCP
}

var (
	snapMu sync.Mutex
	snap   []winAdapter
	snapAt time.Time
)

// One PowerShell call returns every adapter that is up, with its *static* DNS
// servers read from the registry. Reading the registry (not Get-DnsClientServerAddress)
// is what tells "static" apart from "handed out by DHCP", so a restore never turns
// DHCP-provided servers into permanent static ones.
const psSnapshot = `
$ErrorActionPreference = 'Stop'
$list = @(Get-NetAdapter | Where-Object { $_.Status -eq 'Up' } | ForEach-Object {
  $k = 'HKLM:\SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces\' + $_.InterfaceGuid
  $ns = (Get-ItemProperty -Path $k -Name NameServer -ErrorAction SilentlyContinue).NameServer
  [pscustomobject]@{ Name = $_.Name; Static = [string]$ns }
})
ConvertTo-Json -InputObject $list -Compress
`

func snapshot() ([]winAdapter, error) {
	snapMu.Lock()
	defer snapMu.Unlock()
	if snap != nil && time.Since(snapAt) < 3*time.Second {
		return snap, nil
	}
	o, err := ps(psSnapshot)
	if err != nil {
		return nil, err
	}
	o = strings.TrimSpace(strings.TrimPrefix(o, "\ufeff"))
	var list []winAdapter
	switch {
	case o == "" || o == "null":
	case strings.HasPrefix(o, "{"): // PowerShell 5 may unwrap a one-item array
		var one winAdapter
		if err := json.Unmarshal([]byte(o), &one); err != nil {
			return nil, err
		}
		list = []winAdapter{one}
	default:
		if err := json.Unmarshal([]byte(o), &list); err != nil {
			return nil, err
		}
	}
	if list == nil {
		list = []winAdapter{}
	}
	snap, snapAt = list, time.Now()
	return snap, nil
}

func invalidate() {
	snapMu.Lock()
	snap = nil
	snapMu.Unlock()
}

func services() ([]string, error) {
	l, err := snapshot()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(l))
	for _, a := range l {
		names = append(names, a.Name)
	}
	return names, nil
}

func current(svc string) ([]string, error) {
	l, err := snapshot()
	if err != nil {
		return nil, err
	}
	for _, a := range l {
		if a.Name == svc {
			return splitServers(a.Static), nil // empty = automatic (DHCP)
		}
	}
	return nil, errors.New("adapter not found: " + svc)
}

func splitServers(s string) []string {
	return strings.FieldsFunc(strings.TrimSpace(s), func(r rune) bool {
		return r == ',' || r == ' ' || r == ';'
	})
}

const psSet = `
$ErrorActionPreference = 'Stop'
if ($env:BLK_SERVERS) {
  Set-DnsClientServerAddress -InterfaceAlias $env:BLK_IF -ServerAddresses ($env:BLK_SERVERS -split ',')
} else {
  Set-DnsClientServerAddress -InterfaceAlias $env:BLK_IF -ResetServerAddresses
}
`

func set(svc string, servers []string) error {
	defer invalidate()
	_, err := ps(psSet, "BLK_IF="+svc, "BLK_SERVERS="+strings.Join(servers, ","))
	return err
}

func flush() {
	_, _ = out("ipconfig", "/flushdns")
}

const psPrimary = `
$ErrorActionPreference = 'Stop'
$r = Get-NetRoute -DestinationPrefix '0.0.0.0/0' | ForEach-Object {
  $i = Get-NetIPInterface -InterfaceIndex $_.ifIndex -AddressFamily IPv4
  [pscustomobject]@{ Idx = $_.ifIndex; M = $_.RouteMetric + $i.InterfaceMetric }
} | Sort-Object M | Select-Object -First 1
(Get-NetAdapter -InterfaceIndex $r.Idx).Name
`

// PrimaryService returns the adapter that carries the default route.
func PrimaryService() (string, error) {
	o, err := ps(psPrimary)
	if err != nil {
		return "", err
	}
	name := strings.TrimSpace(strings.TrimPrefix(o, "\ufeff"))
	if name == "" {
		return "", errors.New("no default route")
	}
	return name, nil
}

// No redirect on Windows: bind 127.0.0.1:53 directly instead.

func EnablePF(port int, lanIf string) error {
	if port == 53 {
		return nil
	}
	return errors.New(`port redirection is not available on Windows: set blockerd's dns to "127.0.0.1:53" and leave pf off`)
}

func DisablePF() error { return nil }

func PFRuleActive(port int) bool { return false }
