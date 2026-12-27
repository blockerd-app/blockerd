#!/bin/sh
set -u

if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
    systemctl daemon-reload >/dev/null 2>&1 || true
fi

if [ "${1:-}" = "purge" ]; then
    rm -rf /var/lib/blockerd
    if id -u blockerd >/dev/null 2>&1 && command -v userdel >/dev/null 2>&1; then
        userdel blockerd >/dev/null 2>&1 || true
    fi
fi
exit 0
