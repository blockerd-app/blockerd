#!/usr/bin/env bash
set -u

# Re-run as root once, so there are no repeated sudo calls
if [ "$(id -u)" -ne 0 ]; then exec sudo "$0" "$@"; fi

PURGE=0
[ "${1:-}" = "--purge" ] && PURGE=1 # also delete data, config and logs

echo "=== BLOCKER UNINSTALLER ==="

# Run a command with a hard time limit (macOS has no `timeout`)
run_t() {
    local secs=$1
    shift
    "$@" &
    local pid=$!
    (
        sleep "$secs"
        kill -9 "$pid" 2>/dev/null
    ) &
    local w=$!
    wait "$pid" 2>/dev/null
    local rc=$?
    kill "$w" 2>/dev/null
    wait "$w" 2>/dev/null
    return $rc
}

# 1. Quit the app
pkill -x BlockerD 2>/dev/null || true
pkill -x Blocker 2>/dev/null || true

# 2. Stop the daemons. SIGTERM lets blockerd restore DNS and pf itself.
for label in app.blockerd.service app.blockerd.pf com.local.dnsfilter.service com.local.dnsfilter.pf local.blocker-service local.blocker-pf; do
    run_t 8 launchctl bootout "system/$label" >/dev/null 2>&1 || true
done
sleep 1
pkill -x blockerd-daemon 2>/dev/null || true
pkill -x blockerd 2>/dev/null || true
sleep 1
pkill -9 -x blockerd-daemon 2>/dev/null || true
pkill -9 -x blockerd 2>/dev/null || true

# 3. Safety net: restore DNS on any network service still pointing at 127.0.0.1
networksetup -listallnetworkservices | tail -n +2 | grep -v '^\*' | while IFS= read -r s; do
    if run_t 5 networksetup -getdnsservers "$s" 2>/dev/null | grep -qx '127.0.0.1'; then
        echo "Restoring DNS on: $s"
        run_t 5 networksetup -setdnsservers "$s" Empty
    fi
done
dscacheutil -flushcache 2>/dev/null || true
killall -HUP mDNSResponder 2>/dev/null || true

# 4. pf: flush daemon-managed and pf.conf-managed anchors
for a in app.blockerd com.apple/app.blockerd com.local.dnsfilter com.apple/com.local.dnsfilter com.apple/blocker local.pihole; do
    pfctl -a "$a" -F all >/dev/null 2>&1 || true
done
for bak in /etc/pf.conf.blockerd.bak /etc/pf.conf.dnsfilter.bak; do
    if [ -f "$bak" ] && ! grep -qE 'app\.blockerd|com\.local\.dnsfilter' "$bak" 2>/dev/null; then
        cp "$bak" /etc/pf.conf
        chmod 644 /etc/pf.conf
        break
    fi
done
if grep -qE 'app\.blockerd|com\.local\.dnsfilter' /etc/pf.conf 2>/dev/null; then
    cp /etc/pf.conf "/etc/pf.conf.blockerd-bak.$(date +%s)"
    sed -i '' '/app\.blockerd/d; /com\.local\.dnsfilter/d' /etc/pf.conf
fi
rm -f /etc/pf.anchors/app.blockerd /etc/pf-blockerd-anchor.conf /etc/pf.conf.blockerd.bak /etc/pf.anchors/com.local.dnsfilter /etc/pf-dnsfilter-anchor.conf /etc/pf.conf.dnsfilter.bak
pfctl -f /etc/pf.conf >/dev/null 2>&1 || true # reload only; don't change enabled state
# 5. Remove the app, legacy files and shared data
rm -rf /Applications/BlockerD.app /Applications/Blocker.app
rm -f /Library/LaunchDaemons/app.blockerd.service.plist \
    /Library/LaunchDaemons/app.blockerd.pf.plist \
    /Library/LaunchDaemons/com.local.dnsfilter.service.plist \
    /Library/LaunchDaemons/com.local.dnsfilter.pf.plist
rm -f /usr/local/bin/blocker
rm -rf /usr/local/share/blocker /usr/local/share/blockerd

if [ "$PURGE" -eq 1 ]; then
    rm -rf "/Library/Application Support/BlockerD" "/Library/Application Support/Blocker"
    rm -f /var/log/blockerd.err /var/log/blockerd.log /var/log/blockerd-pf.* /var/log/dnsfilter-service.* /var/log/dnsfilter-pf.* /var/log/blocker-postinstall.log
fi

# 6. Forget the package receipt so a reinstall behaves like a fresh install
for id in $(pkgutil --pkgs 2>/dev/null | grep -iE 'blockerd|blocker|dnsfilter'); do
    pkgutil --forget "$id" >/dev/null 2>&1 || true
done

echo
echo "Uninstall complete. Current DNS settings:"
networksetup -listallnetworkservices | tail -n +2 | grep -v '^\*' | while IFS= read -r s; do
    echo "- $s: $(networksetup -getdnsservers "$s" | tr '\n' ' ')"
done
[ "$PURGE" -eq 0 ] && echo "Data kept in /Library/Application Support/BlockerD (run with --purge to delete)."
