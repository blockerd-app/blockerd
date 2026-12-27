#!/bin/sh
set -e

DATA_DIR="/var/lib/blockerd"
CONFIG="$DATA_DIR/config.json"

# Create dedicated unprivileged system user for blockerd
if ! id -u blockerd >/dev/null 2>&1; then
    if command -v useradd >/dev/null 2>&1; then
        useradd --system --no-create-home --home-dir "$DATA_DIR" --shell /usr/sbin/nologin blockerd 2>/dev/null || true
    elif command -v adduser >/dev/null 2>&1; then
        adduser --system --no-create-home --home "$DATA_DIR" --group blockerd 2>/dev/null || true
    fi
fi

mkdir -p "$DATA_DIR"

LAN_IP=$(hostname -I 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i !~ /^127\./ && $i !~ /:/){print $i; exit}}')
DNS_LISTEN=":53"
PORT53_CONFLICT=""
PORT53_KIND=""

# Check if port 53 is already in use by another process (ignoring blockerd itself on upgrades)
detect_port53_conflict() {
    lines=""
    if command -v ss >/dev/null 2>&1; then
        u_lines=$(ss -H -lnup 'sport = :53' 2>/dev/null || true)
        t_lines=$(ss -H -lntp 'sport = :53' 2>/dev/null || true)
        lines=$(printf '%s\n%s\n' "$u_lines" "$t_lines" | grep -v '^[[:space:]]*$' | grep -v '"blockerd"' || true)
    elif command -v lsof >/dev/null 2>&1; then
        lines=$(lsof -nP -i :53 2>/dev/null | awk 'NR>1 && $1 != "blockerd"' || true)
    fi
    [ -z "$lines" ] && return 1

    PORT53_CONFLICT="$lines"
    # Check whether anything binds wildcard (0.0.0.0, *, [::], ::) or the server's LAN IP.
    if printf '%s\n' "$lines" | grep -qE '(0\.0\.0\.0:53|\*:53|\[::\]:53|:::53)'; then
        PORT53_KIND="wildcard"
    elif [ -n "$LAN_IP" ] && printf '%s\n' "$lines" | grep -qF "${LAN_IP}:53"; then
        PORT53_KIND="lan"
    else
        # Only loopback addresses (e.g. systemd-resolved on 127.0.0.53:53) hold port 53,
        # so binding BlockerD to <LAN_IP>:53 will work cleanly with zero conflict.
        PORT53_KIND="loopback"
    fi
    return 0
}

is_interactive() {
    [ "${DEBIAN_FRONTEND:-}" != "noninteractive" ] && [ -r /dev/tty ] && [ -w /dev/tty ]
}

prompt_tty() {
    prompt_msg="$1"
    ans=""
    printf '%s' "$prompt_msg" >/dev/tty
    IFS= read -r ans </dev/tty || ans=""
    printf '%s' "$ans"
}

# Only run port-53 conflict negotiation on fresh installs (preserve existing config on upgrades)
IS_FRESH=0
if [ ! -f "$CONFIG" ]; then
    IS_FRESH=1
    if detect_port53_conflict; then
        echo
        echo "=================================================================="
        echo "  WARNING: Port 53 is already in use on this machine!"
        echo "=================================================================="
        printf '%s\n' "$PORT53_CONFLICT" | sed 's/^/  /'
        echo

        if [ "$PORT53_KIND" = "loopback" ] && [ -n "$LAN_IP" ]; then
            echo "  Another local resolver (e.g. systemd-resolved) is bound to loopback"
            echo "  only, so BlockerD can bind directly to ${LAN_IP}:53 and run"
            echo "  alongside it with zero conflict and no OS changes."
            echo
            if [ "${BLOCKERD_BIND_LAN_IP:-}" = "1" ]; then
                DNS_LISTEN="${LAN_IP}:53"
                echo "  -> Using ${DNS_LISTEN} (BLOCKERD_BIND_LAN_IP=1)."
            elif is_interactive; then
                ans=$(prompt_tty "  Use ${LAN_IP}:53 for BlockerD DNS? [Y/n]: ")
                case "$ans" in
                    [Nn]*)
                        echo "  Keeping :53. To free port 53 from systemd-resolved later, run:"
                        echo "    sudo mkdir -p /etc/systemd/resolved.conf.d"
                        echo "    printf '[Resolve]\\nDNSStubListener=no\\n' | sudo tee /etc/systemd/resolved.conf.d/blockerd.conf"
                        echo "    sudo systemctl restart systemd-resolved blockerd"
                        ;;
                    *)
                        DNS_LISTEN="${LAN_IP}:53"
                        echo "  -> Configured BlockerD DNS on ${DNS_LISTEN}."
                        ;;
                esac
            else
                echo "  Non-interactive install detected; keeping :53 in $CONFIG."
                echo "  To run alongside systemd-resolved, set \"dns\": \"${LAN_IP}:53\" in $CONFIG"
                echo "  (or re-run with BLOCKERD_BIND_LAN_IP=1), or disable DNSStubListener=no."
            fi
        else
            echo "  ERROR: Port 53 is bound on all interfaces or ${LAN_IP:-your LAN IP}."
            echo "  BlockerD will NOT stop your existing DNS service automatically."
            echo "  Options:"
            echo "    1. Stop/disable the existing DNS service, then run: sudo systemctl restart blockerd"
            echo "    2. Run BlockerD on an alternate port (e.g. :5353) behind your existing DNS forwarder"
            echo
            if is_interactive; then
                ans=$(prompt_tty "  Configure BlockerD on alternate port :5353 instead? [y/N]: ")
                case "$ans" in
                    [Yy]*)
                        DNS_LISTEN=":5353"
                        echo "  -> Configured BlockerD DNS on :5353."
                        ;;
                    *)
                        echo "  Keeping :53 in $CONFIG (start will retry until port 53 is free)."
                        ;;
                esac
            fi
        fi
        echo
    fi

    cat >"$CONFIG" <<EOF
{
  "mode": "server",
  "dns": "${DNS_LISTEN}",
  "http": "0.0.0.0:8553",
  "data": "/var/lib/blockerd",
  "upstream": ["1.1.1.1:53", "9.9.9.9:53"],
  "sysdns": false,
  "pf": false,
  "advertise": true,
  "enroll": "auto",
  "retain-days": 30,
  "list-refresh": "24h",
  "category-catalog-url": "",
  "page-count-cap": 10000
}
EOF
fi

if id -u blockerd >/dev/null 2>&1; then
    chown -R blockerd:blockerd "$DATA_DIR"
fi
chmod 750 "$DATA_DIR"
chmod 600 "$CONFIG"

if command -v sysctl >/dev/null 2>&1 && [ -f /etc/sysctl.d/99-blocker.conf ]; then
    sysctl -q -p /etc/sysctl.d/99-blocker.conf 2>/dev/null || true
fi

if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
    systemctl daemon-reload || true
    systemctl enable blockerd.service || true
    if systemctl is-active --quiet blockerd.service; then
        systemctl restart blockerd.service || true
    else
        systemctl start blockerd.service || true
    fi
    sleep 1
    if ! systemctl is-active --quiet blockerd.service; then
        echo
        echo "  WARNING: blockerd.service did not stay active after start."
        echo "  Recent logs:"
        journalctl -u blockerd.service -n 8 --no-pager 2>/dev/null | sed 's/^/    /' || true
        echo
    fi
fi

EFFECTIVE_DNS=$(sed -n 's/.*"dns"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$CONFIG" 2>/dev/null | head -n 1)
echo
echo "=== BlockerD DNS Server installed ==="
echo "  Config:    $CONFIG"
echo "  DNS Addr:  ${EFFECTIVE_DNS:-:53}"
echo "  Dashboard: http://${LAN_IP:-<server-ip>}:8553"
echo "  API Token: sudo cat $DATA_DIR/api-token"
echo "  Status:    systemctl status blockerd"
if [ "$IS_FRESH" -eq 0 ] && [ "${EFFECTIVE_DNS:-:53}" = ":53" ] && detect_port53_conflict; then
    echo "  WARNING:   Port 53 appears occupied by another service. Edit $CONFIG"
    echo "             (e.g. \"dns\": \"${LAN_IP:-<server-ip>}:53\") and run: sudo systemctl restart blockerd"
fi
echo

exit 0
