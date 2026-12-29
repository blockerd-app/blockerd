#!/usr/bin/env bash
set -u

# Re-run as root once so there are no repeated sudo prompts
if [ "$(id -u)" -ne 0 ]; then exec sudo "$0" "$@"; fi

PURGE=0
RESTORE_ONLY=0
for arg in "$@"; do
    case "$arg" in
        --purge) PURGE=1 ;;
        --restore-only) RESTORE_ONLY=1 ;;
    esac
done

echo "=== BLOCKERD LINUX UNINSTALLER ==="

# 1. Stop desktop client & systemd service
pkill -x blockerd-client 2>/dev/null || true
systemctl disable --now blockerd 2>/dev/null || true
rm -f /etc/systemd/system/blockerd.service
systemctl daemon-reload 2>/dev/null || true
pkill -x blockerd 2>/dev/null || true
sleep 1
pkill -9 -x blockerd 2>/dev/null || true

# 2. Remove nftables NAT redirect table (if loaded)
if command -v nft >/dev/null 2>&1; then
    nft delete table ip blocker 2>/dev/null || true
fi

# 3. Restore system DNS across systemd-resolved, NetworkManager, and /etc/resolv.conf
if command -v resolvectl >/dev/null 2>&1 && systemctl is-active --quiet systemd-resolved 2>/dev/null; then
    for link in $(resolvectl dns 2>/dev/null | sed -n 's/^Link [0-9]* (\([^)]*\)):.*/\1/p'); do
        [ "$link" = "lo" ] && continue
        echo "Reverting systemd-resolved link: $link"
        resolvectl revert "$link" 2>/dev/null || true
        networkctl reconfigure "$link" 2>/dev/null || true
        nmcli device reapply "$link" 2>/dev/null || true
    done
    resolvectl flush-caches 2>/dev/null || true
fi

if command -v nmcli >/dev/null 2>&1 && [ "$(nmcli -t -f RUNNING general 2>/dev/null)" = "running" ]; then
    nmcli -t -f UUID,DEVICE,TYPE connection show --active 2>/dev/null | while IFS=: read -r uuid dev typ; do
        [ -z "$uuid" ] || [ "$dev" = "lo" ] || [ "$typ" = "loopback" ] && continue
        cur=$(nmcli -g ipv4.dns connection show uuid "$uuid" 2>/dev/null || true)
        if echo "$cur" | grep -q '127\.0\.0\.1'; then
            echo "Restoring NetworkManager connection: $dev ($uuid)"
            nmcli connection modify uuid "$uuid" ipv4.dns "" ipv4.ignore-auto-dns no ipv6.ignore-auto-dns no 2>/dev/null || true
            nmcli device reapply "$dev" 2>/dev/null || nmcli connection up uuid "$uuid" 2>/dev/null || true
        fi
    done
fi

if [ -f /etc/resolv.conf ] && [ ! -L /etc/resolv.conf ] && grep -q '# managed by Blocker' /etc/resolv.conf 2>/dev/null; then
    echo "Cleaning Blocker entries from /etc/resolv.conf"
    sed -i '/# managed by Blocker/d; /^nameserver[[:space:]]\+127\.0\.0\.1$/d' /etc/resolv.conf 2>/dev/null || true
fi

command -v nscd >/dev/null 2>&1 && nscd -i hosts 2>/dev/null || true

if [ "$RESTORE_ONLY" -eq 1 ]; then
    echo
    echo "System defaults restored. Re-enable BlockerD anytime from the desktop app or systemd."
    exit 0
fi

# 4. Remove installed binaries, desktop entry, and logs
rm -f /usr/local/bin/blockerd /usr/local/bin/blockerd-client \
      /usr/share/applications/blockerd.desktop \
      /usr/share/icons/hicolor/256x256/apps/blockerd.png \
      /var/log/blockerd.log

if [ "$PURGE" -eq 1 ]; then
    rm -rf /var/lib/blockerd
    echo "Deleted /var/lib/blockerd."
else
    echo "Data kept in /var/lib/blockerd (re-run with --purge to delete)."
fi

echo "Linux uninstall complete."
