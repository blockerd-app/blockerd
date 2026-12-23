// Package sysdns points macOS network services at the local resolver and
// restores the user's original settings afterwards. Requires root.
package sysdns

//
// import (
// 	"encoding/json"
// 	"errors"
// 	"fmt"
// 	"os"
// 	"os/exec"
// 	"path/filepath"
// 	"strings"
//
// 	"github.com/blockerd-app/blockerd/internal/model"
// )
//
// const local = "127.0.0.1"
//
// // Backup maps network service -> original DNS servers (empty = automatic/DHCP).
// type Backup map[string][]string
//
// func backupPath(dir string) string { return filepath.Join(dir, "dns-backup.json") }
//
// func services() ([]string, error) {
// 	out, err := exec.Command("networksetup", "-listallnetworkservices").Output()
// 	if err != nil {
// 		return nil, err
// 	}
// 	var svcs []string
// 	for i, l := range strings.Split(string(out), "\n") {
// 		l = strings.TrimSpace(l)
// 		if i == 0 || l == "" || strings.HasPrefix(l, "*") { // header / disabled
// 			continue
// 		}
// 		svcs = append(svcs, l)
// 	}
// 	return svcs, nil
// }
//
// func current(svc string) ([]string, error) {
// 	out, err := exec.Command("networksetup", "-getdnsservers", svc).Output()
// 	if err != nil {
// 		return nil, err
// 	}
// 	s := strings.TrimSpace(string(out))
// 	if strings.Contains(s, "aren't any") {
// 		return nil, nil
// 	}
// 	return strings.Fields(s), nil
// }
//
// func set(svc string, servers []string) error {
// 	args := append([]string{"-setdnsservers", svc}, servers...)
// 	if len(servers) == 0 {
// 		args = append(args, "Empty")
// 	}
// 	if out, err := exec.Command("networksetup", args...).CombinedOutput(); err != nil {
// 		return fmt.Errorf("networksetup %s: %v: %s", svc, err, out)
// 	}
// 	return nil
// }
//
// func flush() {
// 	_ = exec.Command("dscacheutil", "-flushcache").Run()
// 	_ = exec.Command("killall", "-HUP", "mDNSResponder").Run()
// }
//
// func load(dir string) Backup {
// 	b := Backup{}
// 	if data, err := os.ReadFile(backupPath(dir)); err == nil {
// 		_ = json.Unmarshal(data, &b)
// 	}
// 	return b
// }
//
// func save(dir string, b Backup) error {
// 	data, _ := json.MarshalIndent(b, "", "  ")
// 	return os.WriteFile(backupPath(dir), data, 0o600)
// }
//
// func ApplyNetwork(req model.NetworkReq, dataDir string, pfPort int) error {
// 	var steps []func() error
// 	lanIf := ""
// 	if req.LanIf != nil {
// 		lanIf = *req.LanIf
// 	}
// 	if req.PF != nil {
// 		on := *req.PF
// 		steps = append(steps, func() error {
// 			if on {
// 				return EnablePF(pfPort, lanIf)
// 			}
// 			return DisablePF()
// 		})
// 	}
// 	if req.SysDNS != nil {
// 		on := *req.SysDNS
// 		step := func() error {
// 			if on {
// 				return Apply(dataDir)
// 			}
// 			return Restore(dataDir)
// 		}
// 		// DNS on: pf first, then point the system at it.
// 		// DNS off: restore DNS first, so it never points at a dead resolver.
// 		if on {
// 			steps = append(steps, step)
// 		} else {
// 			steps = append([]func() error{step}, steps...)
// 		}
// 	}
//
// 	var errs []error
// 	for _, step := range steps {
// 		if err := step(); err != nil {
// 			errs = append(errs, err)
// 			if req.SysDNS != nil && *req.SysDNS { // enabling: stop at first failure
// 				break
// 			}
// 		}
// 	}
// 	return errors.Join(errs...)
// }
//
// // Apply sets 127.0.0.1 on every enabled network service. It is idempotent and
// // safe to call periodically: new services (VPN, USB Ethernet) are picked up
// // and their original DNS is recorded before being replaced.
// func Apply(dir string) error {
// 	svcs, err := services()
// 	if err != nil {
// 		return err
// 	}
// 	bk := load(dir)
// 	changed := false
// 	for _, svc := range svcs {
// 		cur, err := current(svc)
// 		if err != nil {
// 			continue
// 		}
// 		if len(cur) == 1 && cur[0] == local {
// 			continue
// 		}
// 		if _, known := bk[svc]; !known {
// 			bk[svc] = cur
// 		}
// 		if err := save(dir, bk); err != nil { // persist BEFORE changing anything
// 			return err
// 		}
// 		if err := set(svc, []string{local}); err != nil {
// 			return err
// 		}
// 		changed = true
// 	}
// 	if changed {
// 		flush()
// 	}
// 	return nil
// }
//
// // Restore puts every service back to its recorded DNS and deletes the backup.
// func Restore(dir string) error {
// 	bk := load(dir)
// 	var firstErr error
// 	for svc, servers := range bk {
// 		if err := set(svc, servers); err != nil && firstErr == nil {
// 			firstErr = err
// 		}
// 	}
// 	if firstErr == nil {
// 		_ = os.Remove(backupPath(dir))
// 	}
// 	flush()
// 	return firstErr
// }
//
// // PrimaryService returns the network service carrying the default route.
// func PrimaryService() (string, error) {
// 	out, err := exec.Command("route", "-n", "get", "default").Output()
// 	if err != nil {
// 		return "", err
// 	}
// 	iface := ""
// 	for _, l := range strings.Split(string(out), "\n") {
// 		if f := strings.Fields(l); len(f) == 2 && f[0] == "interface:" {
// 			iface = f[1]
// 		}
// 	}
// 	hp, err := exec.Command("networksetup", "-listallhardwareports").Output()
// 	if err != nil {
// 		return "", err
// 	}
// 	port := ""
// 	for _, l := range strings.Split(string(hp), "\n") {
// 		l = strings.TrimSpace(l)
// 		if strings.HasPrefix(l, "Hardware Port:") {
// 			port = strings.TrimSpace(strings.TrimPrefix(l, "Hardware Port:"))
// 		}
// 		if f := strings.Fields(l); len(f) == 2 && f[0] == "Device:" && f[1] == iface && port != "" {
// 			return port, nil
// 		}
// 	}
// 	return "", fmt.Errorf("no network service for interface %q", iface)
// }
//
// // ApplyPrimary points only the *current* network service at 127.0.0.1 and puts
// // every other service we touched back. Call periodically: it follows
// // Wi-Fi <-> Ethernet switches. Falls back to Apply (all services) if the
// // primary service cannot be determined (e.g. on a VPN tunnel).
// func ApplyPrimary(dir string) error {
// 	primary, err := PrimaryService()
// 	if err != nil {
// 		return Apply(dir)
// 	}
// 	bk := load(dir)
// 	changed := false
// 	for svc, orig := range bk {
// 		if svc != primary && set(svc, orig) == nil {
// 			delete(bk, svc)
// 			changed = true
// 		}
// 	}
// 	cur, err := current(primary)
// 	if err != nil {
// 		return err
// 	}
// 	if len(cur) != 1 || cur[0] != local {
// 		if _, known := bk[primary]; !known {
// 			bk[primary] = cur
// 		}
// 		if err := save(dir, bk); err != nil { // persist BEFORE changing anything
// 			return err
// 		}
// 		if err := set(primary, []string{local}); err != nil {
// 			return err
// 		}
// 		changed = true
// 	} else if changed {
// 		_ = save(dir, bk)
// 	}
// 	if changed {
// 		flush()
// 	}
// 	return nil
// }
