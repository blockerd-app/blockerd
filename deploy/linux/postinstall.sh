#!/bin/sh
set -e

DATA_DIR="/var/lib/blockerd"
CONFIG="$DATA_DIR/config.json"

mkdir -p "$DATA_DIR"
chmod 755 "$DATA_DIR"

# Seed default standalone config on first install only; preserve user settings on upgrade
if [ ! -f "$CONFIG" ]; then
    cat >"$CONFIG" <<'EOF'
{
  "mode": "standalone",
  "dns": "127.0.0.1:5300",
  "http": "127.0.0.1:8553",
  "data": "/var/lib/blockerd",
  "upstream": ["1.1.1.1:53", "9.9.9.9:53"],
  "sysdns": true,
  "pf": true,
  "pf-port": 5300,
  "retain-days": 30,
  "list-refresh": "24h",
  "category-catalog-url": "",
  "advertise": false,
  "enroll": "auto"
}
EOF
fi
chmod 600 "$CONFIG"

if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
    systemctl daemon-reload || true
    systemctl enable --now blockerd.service || true
fi

command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database /usr/share/applications >/dev/null 2>&1 || true
command -v gtk-update-icon-cache >/dev/null 2>&1 && gtk-update-icon-cache -f /usr/share/icons/hicolor >/dev/null 2>&1 || true

exit 0
