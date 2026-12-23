#!/bin/sh
set -u

case "${1:-}" in
    upgrade|1)
        if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
            systemctl stop blockerd.service >/dev/null 2>&1 || true
        fi
        exit 0
        ;;
esac

if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
    systemctl disable --now blockerd.service >/dev/null 2>&1 || true
fi
exit 0
