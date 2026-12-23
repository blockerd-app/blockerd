package backend

import (
	"os"
	"path/filepath"
	"strings"
)

func darwinRootCleanupScript(uninstallAll, purgeData bool) string {
	var b strings.Builder
	b.WriteString(`#!/bin/bash
set -u
for label in com.local.dnsfilter com.local.dnsfilter.service com.local.dnsfilter.pf local.blocker-service local.blocker-pf; do
  /bin/launchctl bootout "system/$label" >/dev/null 2>&1 || true
done
/usr/bin/pkill -x blockerd >/dev/null 2>&1 || true
sleep 1
/usr/bin/pkill -9 -x blockerd >/dev/null 2>&1 || true

for a in com.local.dnsfilter com.apple/com.local.dnsfilter com.apple/blocker local.pihole; do
  /sbin/pfctl -a "$a" -F all >/dev/null 2>&1 || true
done
if [ -f /etc/pf.conf.dnsfilter.bak ] && ! /usr/bin/grep -q 'com\.local\.dnsfilter' /etc/pf.conf.dnsfilter.bak 2>/dev/null; then
  /bin/cp /etc/pf.conf.dnsfilter.bak /etc/pf.conf
  /bin/chmod 644 /etc/pf.conf
  /bin/rm -f /etc/pf.conf.dnsfilter.bak
elif /usr/bin/grep -q 'com\.local\.dnsfilter' /etc/pf.conf 2>/dev/null; then
  /usr/bin/sed -i '' '/com\.local\.dnsfilter/d' /etc/pf.conf
fi
/bin/rm -f /etc/pf.anchors/com.local.dnsfilter /etc/pf-dnsfilter-anchor.conf /etc/pf.conf.dnsfilter.bak
/sbin/pfctl -f /etc/pf.conf >/dev/null 2>&1 || true

/usr/sbin/networksetup -listallnetworkservices 2>/dev/null | /usr/bin/tail -n +2 | /usr/bin/grep -v '^\*' | while IFS= read -r s; do
  [ -n "$s" ] && /usr/sbin/networksetup -setdnsservers "$s" Empty >/dev/null 2>&1 || true
done
/usr/bin/dscacheutil -flushcache >/dev/null 2>&1 || true
/usr/bin/killall -HUP mDNSResponder >/dev/null 2>&1 || true

/bin/rm -f /Library/LaunchDaemons/com.local.dnsfilter.plist \
           /Library/LaunchDaemons/com.local.dnsfilter.service.plist \
           /Library/LaunchDaemons/com.local.dnsfilter.pf.plist \
           /usr/local/bin/blocker
`)
	if uninstallAll {
		b.WriteString(`/bin/rm -f /usr/local/libexec/blockerd /var/log/dnsfilter-service.* /var/log/dnsfilter-pf.* /var/log/blocker-postinstall.log /var/log/blockerd.log
/bin/rm -rf /usr/local/share/blocker
`)
		if purgeData {
			b.WriteString(`/bin/rm -rf "/Library/Application Support/Blocker"
`)
		}
		b.WriteString(`for id in $(/usr/sbin/pkgutil --pkgs 2>/dev/null | /usr/bin/grep -iE 'blocker|dnsfilter' || true); do
  /usr/sbin/pkgutil --forget "$id" >/dev/null 2>&1 || true
done
/usr/bin/nohup /bin/sh -c 'sleep 1.5; /bin/rm -rf /Applications/Blocker.app' </dev/null >/dev/null 2>&1 &
`)
	}
	return b.String()
}

// RestoreSystemDefaults reverts all root-level macOS changes (LaunchDaemons, PF anchors,
// /etc/pf.conf, and network DNS) while keeping the app installed so it can be re-enabled.
func RestoreSystemDefaults() error {
	return runElevated(darwinRootCleanupScript(false, false))
}

// UninstallBlocker reverts all root-level macOS changes and removes installed files and app.
func UninstallBlocker(purgeData bool) error {
	if err := runElevated(darwinRootCleanupScript(true, purgeData)); err != nil {
		return err
	}
	if purgeData {
		if cfgDir, err := os.UserConfigDir(); err == nil {
			_ = os.RemoveAll(filepath.Join(cfgDir, "blocker-client"))
		}
	}
	return nil
}

// EmergencyRestoreDNS is a last resort when the daemon is dead and DNS is stuck on 127.0.0.1.
func EmergencyRestoreDNS() error {
	return RestoreSystemDefaults()
}
