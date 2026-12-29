# Blocker Linux Server — Build & Deployment Guide

This guide covers building, deploying, configuring, and maintaining the headless **Blocker DNS Server** (`blockerd`) on a Linux server (Ubuntu, Debian, Fedora, RHEL, Rocky, Arch, Raspberry Pi, Proxmox LXC, or NAS) so macOS, Windows, Linux, mobile, and LAN clients can connect to it.

---

## 1. Build the Server Packages

`blockerd` is pure Go (`CGO_ENABLED=0`) with the React Web Console embedded inside the binary. You can cross-build all Linux packages directly from **macOS (Apple Silicon / Intel)** or **Linux** — no Docker or container required.

```bash
make packagelinux-server
```

Output packages are written to `build.noindex/linux-server/`:

| Architecture | Debian / Ubuntu | Fedora / RHEL | Universal |
| --- | --- | --- | --- |
| **x86_64 (`amd64`)** | `BlockerD-Server-linux-amd64.deb` | `BlockerD-Server-linux-amd64.rpm` | `BlockerD-Server-linux-amd64.tar.gz` |
| **ARM64 (`arm64`)** | `BlockerD-Server-linux-arm64.deb` | `BlockerD-Server-linux-arm64.rpm` | `BlockerD-Server-linux-arm64.tar.gz` |

To build for a single architecture or custom version:

```bash
VERSION=1.0.0 ARCHES="amd64" ./scripts/package-linux-server.sh
```

---

## 2. Copy the Package to Your Linux Server

```bash
# Replace amd64 with arm64 (e.g. Raspberry Pi) or .deb with .rpm / .tar.gz as needed
scp build.noindex/linux-server/BlockerD-Server-linux-amd64.deb user@<SERVER_IP>:/tmp/
```

---

## 3. Install on the Linux Server

SSH into the server (`ssh user@<SERVER_IP>`) and run the command for your distribution:

### Ubuntu / Debian
```bash
sudo apt install -y /tmp/BlockerD-Server-linux-amd64.deb
```

### Fedora / Rocky / RHEL
```bash
sudo dnf install -y /tmp/BlockerD-Server-linux-amd64.rpm
```

### Arch / CachyOS / Other Linux (`.tar.gz`)
```bash
tar -xzf /tmp/BlockerD-Server-linux-amd64.tar.gz -C /tmp
sudo /tmp/blockerd-server-*/install.sh
```

> **Linux Desktop App (`BlockerD-Installer-linux-amd64.*`):** The desktop GUI (`blockerd-client`) requires **GTK4** and **WebKitGTK 6.0** (`libwebkitgtk-6.0.so.4`), plus `nftables` and `polkit` for DNS routing. The `.deb` and `.rpm` packages declare these dependencies automatically, and the `.tar.gz` `install.sh` installs them via `pacman` / `apt-get` / `dnf` (e.g. `sudo pacman -S --needed gtk4 webkitgtk-6.0 nftables polkit` on Arch/CachyOS). On Wayland/Hyprland GPUs where WebKitGTK renders blank, launch with `WEBKIT_DISABLE_DMABUF_RENDERER=1 blockerd-client`.

### What the Installer Sets Up
- Binary: `/usr/local/bin/blockerd`
- Systemd service: `/etc/systemd/system/blockerd.service` (runs as unprivileged system user `blocker` with `AmbientCapabilities=CAP_NET_BIND_SERVICE` so it can bind port `53` without running as `root`)
- Data & config directory: `/var/lib/blockerd/` (`chmod 750`, owned by `blockerd:blockerd`)
- Default config: `/var/lib/blockerd/config.json` (created on first install only; preserved on upgrades)

---

## 4. Free Port 53 (Ubuntu / Debian with `systemd-resolved`)

If `sudo systemctl status blockerd` reports `bind: address already in use` on port `53`, disable `systemd-resolved`'s stub listener:

```bash
sudo mkdir -p /etc/systemd/resolved.conf.d
printf "[Resolve]\nDNSStubListener=no\n" | sudo tee /etc/systemd/resolved.conf.d/blocker.conf
sudo ln -sf /run/systemd/resolve/resolv.conf /etc/resolv.conf
sudo systemctl restart systemd-resolved blockerd
```

Verify port `53` is owned by `blockerd`:

```bash
sudo ss -tulpn | grep ':53 '
```

---

## 5. Firewall Configuration

Open DNS (`53/udp`, `53/tcp`), the Web Console / API (`8553/tcp`), and optionally mDNS/Bonjour (`5353/udp`) for LAN auto-discovery.

### UFW (Ubuntu / Debian)
```bash
sudo ufw allow 53/udp
sudo ufw allow 53/tcp
sudo ufw allow 8553/tcp    # Optional: restrict to LAN, e.g.: sudo ufw allow from 192.168.1.0/24 to any port 8553 proto tcp
sudo ufw allow 5353/udp    # Optional: Bonjour/mDNS auto-discovery
```

### firewalld (Fedora / Rocky / RHEL)
```bash
sudo firewall-cmd --permanent --add-service=dns
sudo firewall-cmd --permanent --add-port=8553/tcp
sudo firewall-cmd --permanent --add-service=mdns
sudo firewall-cmd --reload
```

---

## 6. Verify Installation & Retrieve Admin Token

```bash
# Check daemon status and logs
sudo systemctl status blockerd
sudo journalctl -u blockerd -n 30 --no-pager

# Test DNS resolution directly
dig @127.0.0.1 google.com +short

# Check discovery endpoint (should include "mode":"server")
curl -s http://127.0.0.1:8553/api/discovery ; echo

# Read the auto-generated Admin API token
sudo cat /var/lib/blockerd/api-token ; echo
```

Open **`http://<SERVER_IP>:8553`** in a browser and paste the Admin API token when prompted. From the Web Console you can manage:
- **Categories** (12 auto-updating content categories, global or per-client)
- **Upstream DNS** (add, edit, and reorder DoH `https://...` or UDP/TCP upstream resolvers live)
- **Clients** (per-device rules, pause controls, enrollment approvals, token revocation)
- **Blocklists**, **Allow & deny**, **Query log**, and **Backup & restore**

---

## 7. Server Configuration (`/var/lib/blockerd/config.json`)

Default configuration created on first install:

```json
{
  "mode": "server",
  "dns": ":53",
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
```

Common customizations:
- **Manual client approval:** set `"enroll": "approve"` (new desktop clients wait in the **Clients** tab until an admin clicks Approve).
- **Disable client enrollment:** set `"enroll": "off"`.
- **Custom feed refresh interval:** set `"list-refresh": "12h"`.
- **Enable DNS-over-HTTPS (DoH) server:** add `"doh": true`, `"doh-addr": ":8443"`, and either `"doh-cert"` / `"doh-key"` or `"doh-autocert-domain"`.

After editing `/var/lib/blockerd/config.json`, restart the service:

```bash
sudo systemctl restart blockerd
```

---

## 8. Connect Clients

### Desktop Apps (macOS, Windows, Linux)
1. Open the Blocker desktop app → **Network & Servers**.
2. **Same LAN (Auto-discovery):** click **Scan Network**, pick your Linux server, and click **Use This Service**.
3. **Manual IP:** under **Connect Manually by IP**, enter `<SERVER_IP>` and port `8553`:
   - Leave **Admin Token** blank to enroll as a normal client (sees only its own queries and per-client rules).
   - Paste the token from `sudo cat /var/lib/blockerd/api-token` for full Admin Console access.

### Router / DHCP (Network-Wide)
Set your router's LAN DHCP Primary DNS server to `<SERVER_IP>` so phones, TVs, IoT devices, and laptops automatically resolve through Blocker.

---

## 9. Upgrade, Backup & Uninstall

### Upgrade
Install the newer package over the existing one — `/var/lib/blockerd/config.json`, `api-token`, SQLite databases, custom rules, categories, and upstream DNS preferences are preserved:

```bash
sudo apt install -y /tmp/BlockerServer-linux-amd64.deb
```

### Backup
- Use **Web Console → Backup & restore → Export Backup** for a portable JSON export of lists, rules, categories, and client definitions.
- Or back up `/var/lib/blockerd/` directly.

### Uninstall
- **Keep `/var/lib/blockerd` data:**
  ```bash
  sudo apt remove blocker-server      # Ubuntu / Debian
  sudo dnf remove blocker-server      # Fedora / RHEL
  ```
- **Remove everything including `/var/lib/blockerd` and `blocker` user:**
  ```bash
  sudo apt purge blocker-server       # Ubuntu / Debian
  ```

---

## 10. Alternative: Docker Deployment

If you prefer containers on a Linux host (host networking preserves real client IPs for per-client rules/categories and enables Bonjour discovery):

```bash
docker compose up -d --build
docker compose exec blocker cat /data/api-token
```

See [docker-compose.yml](docker-compose.yml) for environment variables (`BLOCKERD_MODE=server`, `BLOCKERD_DNS`, `BLOCKERD_HTTP`, `BLOCKERD_ENROLL`, `BLOCKERD_ADVERTISE`).
