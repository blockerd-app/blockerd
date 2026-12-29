#!/bin/sh
set -u

# On Debian/Ubuntu upgrade ($1=upgrade) or RPM upgrade ($1>=1), only stop cleanly without wiping DNS settings permanently.
case "${1:-}" in
    upgrade|1)
        if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
            systemctl stop blockerd.service >/dev/null 2>&1 || true
        fi
        exit 0
        ;;
esac

# Full package removal: revert systemd service, nftables redirect, and system DNS to defaults
if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
    systemctl disable --now blockerd.service >/dev/null 2>&1 || true
fi
pkill -x blockerd-client >/dev/null 2>&1 || true
pkill -x blockerd >/dev/null 2>&1 || true

if command -v nft >/dev/null 2>&1; then
    nft delete table ip blocker >/dev/null 2>&1 || true
fi

if command -v resolvectl >/dev/null 2>&1 && systemctl is-active --quiet systemd-resolved 2>/dev/null; then
    for link in $(resolvectl dns 2>/dev/null | sed -n 's/^Link [0-9]* (\([^)]*\)):.*/\1/p'); do
        [ "$link" = "lo" ] && continue
        resolvectl revert "$link" >/dev/null 2>&1 || true
        networkctl reconfigure "$link" >/dev/null 2>&1 || true
        nmcli device reapply "$link" >/dev/null 2>&1 || true
    done
    resolvectl flush-caches >/dev/null 2>&1 || true
fi

if command -v nmcli >/dev/null 2>&1 && [ "$(nmcli -t -f RUNNING general 2>/dev/null)" = "running" ]; then
    nmcli -t -f UUID,DEVICE,TYPE connection show --active 2>/dev/null | while IFS=: read -r uuid dev typ; do
        [ -z "$uuid" ] || [ "$dev" = "lo" ] || [ "$typ" = "loopback" ] && continue
        cur=$(nmcli -g ipv4.dns connection show uuid "$uuid" 2>/dev/null || true)
        if echo "$cur" | grep -q '127\.0\.0\.1'; then
            nmcli connection modify uuid "$uuid" ipv4.dns "" ipv4.ignore-auto-dns no ipv6.ignore-auto-dns no >/dev/null 2>&1 || true
            nmcli device reapply "$dev" >/dev/null 2>&1 || nmcli connection up uuid "$uuid" >/dev/null 2>&1 || true
        fi
    done
fi

if [ -f /etc/resolv.conf ] && [ ! -L /etc/resolv.conf ] && grep -q '# managed by Blocker' /etc/resolv.conf 2>/dev/null; then
    sed -i '/# managed by Blocker/d; /^nameserver[[:space:]]\+127\.0\.0\.1$/d' /etc/resolv.conf 2>/dev/null || true
fi

command -v nscd >/dev/null 2>&1 && nscd -i hosts >/dev/null 2>&1 || true
exit 0
