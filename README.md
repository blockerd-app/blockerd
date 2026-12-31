# BlockerD

![BlockerD](assets/logo.svg)

**Sub-millisecond, 100% local DNS ad blocker, tracker filter, and network DNS server written in Go.**

BlockerD runs as a single zero-dependency Go binary (`blockerd`) with an embedded React Web Console, native desktop apps for **macOS** (`BlockerD.app`), **Windows 10/11**, and **Linux Desktop**, plus headless Linux/Raspberry Pi server packages.

- **Website:** https://blockerd.app
- **Downloads:** https://downloads.blockerd.app
- **Community:** https://reddit.com/r/blockerd
- **License:** Apache 2.0 (see [LICENSE](LICENSE))

---

## Features (Community Edition — Open Source)

- **Sub-Millisecond DNS Sinkhole:** High-concurrency UDP, TCP, and RFC 8484 DNS-over-HTTPS (DoH) server with singleflight deduplication, hedged upstream racing, sharded TTL cache (with RFC 8767 serve-stale & background prefetch), and loop protection.
- **1-Click App / Service Blocking & SafeSearch Enforcement:** Block 21 popular apps & platforms in one click (*TikTok*, *YouTube*, *Instagram*, *Roblox*, *Discord*, *Netflix*, *ChatGPT*, etc.) and enforce DNS-level **Google SafeSearch**, **YouTube Restricted Mode** (Strict / Moderate), **Bing**, **DuckDuckGo**, and **Pixabay** SafeSearch (including `HTTPS`/`SVCB` bypass protection) globally or per Group/Device.
- **Client Groups & Time-Based Schedules (Bedtime & Focus Profiles):** Organize devices into color-coded groups (*Kids*, *Work*, *IoT*, *Guest*) with shared always-on categories, and schedule overnight **Internet Bedtime**, **Focus Mode**, or timed category/domain blocks with automatic DNS cache flushes at window boundaries.
- **Domain Debugger ("Why was this blocked / allowed?"):** Trace any domain or URL through every stage of the DNS pipeline (Local DNS, Pause status, Canary, Custom Allow/Deny Rules, Active Schedules, Blocked Apps, Content Categories, Blocklist Feeds, SafeSearch, and DNS Cache + optional live upstream probe) — available in **Filtering → Domain Debugger** and 1-click from every Query Log row.
- **100% Permissive MIT Blocklists & Curated Categories:** One-click category feeds (Ads, Trackers, Malware, Gambling, Adult, Social, Gaming, Streaming, DoH Bypass) plus custom host-list subscriptions and wildcard/regex allow & deny rules (see [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md)).
- **Live DNS Cache Inspector:** Dedicated **Settings → DNS Cache** dashboard showing cache utilization, hit rate, freshness (`fresh` / `prefetch` / `stale`), top cache-hit domains, live TTL countdowns, and 1-click per-record or full-cache eviction.
- **Per-Client Controls & Auto-Discovery:** Automatic LAN hostname, MAC address, and IEEE OUI device-vendor discovery (via Local DNS, mDNS reverse PTR, router PTR, and ARP/neighbor tables with randomized Private MAC detection), smart device icons, per-client pause/resume, per-client category toggles, and per-client allow/deny overrides.
- **1-Click Pi-hole & AdGuard Home Importer:** Drag-and-drop migration in **Settings → Backup & Restore** supporting Pi-hole v5 Teleporter (`.tar.gz`), Pi-hole v6 Teleporter (`.zip` with `gravity.db` + `pihole.toml`), `custom.list`, and `AdGuardHome.yaml` with automatic dry-run preview before merging blocklists, allow/deny rules, Local DNS records, and named clients.
- **Custom Local DNS & Multi-Rule Conditional Forwarding:** Authoritative local `A`, `AAAA`, `CNAME`, wildcard, and automatic `PTR` records, `.local` mDNS resolution, and multiple named split-DNS forwarding rules mapping domains or CIDR subnets (`192.168.50.0/24`, `fd00:1::/48`) to up to 4 failover DNS servers with quick-start templates (Corporate VPN, Homelab, Tailscale MagicDNS, Active Directory) and a live forwarding tester.
- **Real-Time Query Inspection & Retention:** Live SSE query stream, per-client filter, upstream/DoH/answer tooltips, configurable auto-retention, instant date-range or full log clearing, and paginated lists with customizable rows-per-page.
- **SQLite or PostgreSQL Storage:** Zero-config embedded SQLite out of the box, or switch to PostgreSQL (`-db-url`) for multi-million-row home labs and shared multi-node deployments (with built-in SQLite → PostgreSQL migration via `-migrate-from`).
- **Encrypted DNS (DoT `:853`, DoH `/dns-query` & Apple `.mobileconfig`):** Live-configurable RFC 7858 DNS-over-TLS and RFC 8484 DNS-over-HTTPS listeners in **Settings → Encrypted DNS** with 4 certificate modes (Self-Signed LAN, hot-reloaded Cert Files, Paste PEM, Let's Encrypt TLS-ALPN-01), 1-click iOS/iPadOS/macOS `.mobileconfig` profile generator (with optional Home Wi-Fi SSID scoping), and Android Private DNS / Browser guides.
- **Alert Webhooks (Slack, Discord, ntfy, Gotify & Generic JSON):** Non-blocking webhook notifications in **Settings → Alert Webhooks** with 5-minute deduplication cooldown, live delivery log, and 1-click Test button for blocklist sync failures, upstream outages, new LAN devices, and Threat Intel alerts.
- **Post-Quantum Ready TLS (NIST FIPS 203 ML-KEM):** Hybrid ML-KEM key exchange (`X25519MLKEM768`, `SecP256r1MLKEM768`, `SecP384r1MLKEM1024`) enabled by default across inbound DoH/DoT listeners, outbound DoH upstreams, blocklist sync, and alert webhooks — with optional **Strict PQ-Only** (`-pq-tls strict`) mode, live negotiated curve telemetry, ECDSA P-384 self-signed certs, and 256-bit API tokens.
- **High Availability Sync:** Primary/Replica config, rules, blocklists, and Local DNS synchronization across redundant DNS servers.
- **Cross-Platform:** Native macOS SwiftUI app (`macos/`) with transparent `pf` port-53 interception (catches even apps with hardcoded `8.8.8.8:53` / `1.1.1.1:53` DNS and routes them locally or to your home BlockerD server) & corporate VPN split-DNS loopback support, headless Linux / Raspberry Pi `.deb` / `.rpm` / `.tar.gz` server packages, Docker container, and cross-platform Wails client (`windows/`).

### Why Install the Native macOS App (`BlockerD.app`) — Even with a Home Server?
- **Catches Hardcoded DNS (`8.8.8.8:53` / `1.1.1.1:53`):** Router DHCP DNS only covers apps that obey OS DNS settings. `BlockerD.app` uses macOS `pf` transparent port-53 redirection to intercept *all* outbound DNS — including hardcoded resolvers — and route it through your local engine or remote LAN BlockerD server (e.g., Raspberry Pi).
- **Protected Anywhere:** Keep the exact same ad & tracker blocking on hotel, airport, and coffee-shop Wi-Fi away from home.
- **Corporate Split-VPN Safe:** Automatically tracks `/etc/resolver/*` and WireGuard / corporate VPN loopback resolvers so internal company domains never break.
- **Zero-Friction Controls:** Menu-bar live status, 1-click pause, and Bonjour auto-discovery of LAN BlockerD servers.

---

## Open-Core Editions

BlockerD uses an **Open-Core** model. Everything in this repository is 100% open-source under the **Apache 2.0 License** and builds a complete, self-contained Community Edition with zero license checks or nag screens.

| Feature | Community (This Repo — Apache 2.0) | Pro (`blockerd.app` Commercial) |
| --- | :---: | :---: |
| DNS Ad & Tracker Sinkhole (UDP / TCP / DoH) | Yes | Yes |
| Curated Categories, Custom Lists & Regex Rules | Yes | Yes |
| 1-Click App / Service Blocking & DNS SafeSearch / YouTube Restricted Mode | Yes | Yes |
| Client Groups & Time-Based Bedtime / Focus Schedules | Yes | Yes |
| Domain Debugger & Live DNS Cache Inspector | Yes | Yes |
| Per-Client Rules, Categories, Pause & Auto-Discovery (Hostname/MAC/Vendor) | Yes | Yes |
| 1-Click Pi-hole (v5/v6) & AdGuard Home Importer | Yes | Yes |
| Encrypted DNS (DoT `:853`, DoH UI & iOS/macOS `.mobileconfig` Generator) | Yes | Yes |
| Alert Webhooks (Slack, Discord, ntfy, Gotify & Generic JSON) | Yes | Yes |
| Post-Quantum Ready TLS (NIST FIPS 203 ML-KEM Hybrid & Strict Modes) | Yes | Yes |
| Custom Local DNS, Multi-Rule Conditional Forwarding (Domains/Subnets + Failover) & mDNS | Yes | Yes |
| Query Inspection Log, Client Filter, Retention & Cleanup | Yes | Yes |
| SQLite & PostgreSQL (`-db-url`) Backends | Yes | Yes |
| Primary / Replica High Availability Sync | Yes | Yes |
| Native macOS App (incl. Corporate VPN Split-DNS) & Linux / Pi / Docker Packages | Yes | Yes |
| Layer-1 Local AI Threat Intel (DGA, Tunneling, Phishing) | — | Pro |
| Layer-2 LLM Domain Explainer & Security Digest (BYO LLM / Ollama) | — | Pro |
| Built-in MCP Server (`/mcp` Streamable HTTP, Scoped Tokens & Audit Log) | — | Pro |
| Enterprise Admin Portal SSO (OIDC & SAML 2.0 + RBAC) | — | Pro |

Commercial Pro modules plug into the open extension hooks in [`internal/ext/ext.go`](internal/ext/ext.go) and are distributed via official releases at [blockerd.app](https://blockerd.app).

---

## Quick Start

### 1. From Source (Local Dev)

```bash
git clone https://github.com/blockerd-app/blockerd.git
cd blockerd

# Run unit & integration tests
make test

# Build embedded React UI + Go binary -> build.noindex/blockerd
make build

# Run locally on loopback (DNS 127.0.0.1:5300, Portal http://127.0.0.1:8553)
make run-local
```

Verify DNS filtering:

```bash
dig @127.0.0.1 -p 5300 doubleclick.net
```

### 2. Desktop Apps (macOS, Windows & Linux)

All desktop apps support both **Standalone Mode** (local `blockerd` background service) and **Remote Server Mode** (auto-discover or connect to a Raspberry Pi / LAN BlockerD server and forward your device's DNS).

- **macOS (14+, Apple Silicon & Intel):** `brew install --cask blockerd-app/tap/blockerd`
- **Windows (10/11, x64):** Run `BlockerD-Installer-windows-amd64.exe` (or extract `BlockerD-windows-amd64.zip`). Requires WebView2 (pre-installed on Windows 10/11).
- **Linux Desktop (x64):**
  - **Ubuntu / Debian:** `sudo apt install ./BlockerD-Installer-linux-amd64.deb` *(automatically pulls `libgtk-4-1` and `libwebkitgtk-6.0-4`)*
  - **Fedora / RHEL:** `sudo dnf install ./BlockerD-Installer-linux-amd64.rpm` *(automatically pulls `gtk4` and `webkitgtk6.0`)*
  - **Arch / CachyOS / Other (`.tar.gz`):** Extract `BlockerD-Installer-linux-amd64.tar.gz` and run `sudo ./install.sh` *(automatically installs `gtk4`, `webkitgtk-6.0`, `nftables`, and `polkit` via `pacman` if missing)*.
  - *Wayland / Hyprland note:* If the WebKitGTK window renders blank on certain GPUs, launch with `WEBKIT_DISABLE_DMABUF_RENDERER=1 blockerd-client`.

### 3. Linux / Raspberry Pi Headless Server

```bash
# Build .deb, .rpm, and .tar.gz for amd64 & arm64
make packagelinux-server

# Install on Debian / Ubuntu / Raspberry Pi OS
sudo apt install ./build.noindex/linux-server/BlockerD-Server-linux-arm64.deb
```

### 3. Docker

```bash
make docker-up
```

### 4. PostgreSQL Backend (Optional)

Start PostgreSQL using [`deploy/postgres/docker-compose.yml`](deploy/postgres/docker-compose.yml), then point `blockerd` at it:

```bash
blockerd \
  -mode server \
  -dns :53 \
  -http 0.0.0.0:8553 \
  -data /var/lib/blockerd \
  -db-url "postgres://blockerd:PASSWORD@10.0.0.10:5432/blockerd?sslmode=disable"
```

To migrate an existing SQLite database into PostgreSQL on first boot, pass `-migrate-from /var/lib/blockerd/blocker.db` (add `-migrate-queries` to include historical query logs).

---

## DNS-over-HTTPS (DoH)

### Encrypted Upstreams
Configure `-upstream` (or `BLOCKERD_UPSTREAM`) with DoH URLs alongside plain UDP/TCP resolvers:

```bash
blockerd -upstream "https://1.1.1.1/dns-query,https://dns.quad9.net/dns-query,1.1.1.1:53"
```

### Downstream DoH Server (RFC 8484)
Enable `-doh` (`-doh-addr :8443`) with either static PEM certificates (`-doh-cert` / `-doh-key`, hot-reloaded on handshake) or automatic Let's Encrypt TLS-ALPN-01 (`-doh-autocert-domain`).

---

## Benchmarks

Baseline measurements on Apple M4 Pro (`darwin/arm64`):

| Benchmark | Throughput | Latency | Notes |
| --- | ---: | ---: | --- |
| `ServeDNS_Blocked` (100k gravity domains) | **2.47M QPS** | `404 ns/op` | In-process sinkhole (`0.0.0.0`), 9 allocs/op |
| `ServeDNS_Cached` | **2.12M QPS** | `471 ns/op` | In-process LRU cache hit, 8 allocs/op |
| `ServeDNS_FullPipeline` (70% cache / 25% blocked / 5% upstream) | **237k QPS** | `4.2 µs/op` | Non-blocking query logger |
| `UDPServer_E2E` (real UDP sockets) | **44.7k QPS** | `p50: 306 µs`, `p99: 600 µs` | Full wire encode/decode + OS socket round-trip |

Run benchmarks yourself:

```bash
make bench
make bench-live TARGET=127.0.0.1:5300 MODE=mixed
```

---

## Trust & Security Model

- **Admin Token:** Generated automatically at `<data>/api-token` (mode `0600`) whenever `-http` listens beyond loopback (or set via `-token` / `BLOCKERD_TOKEN`).
- **Client Enrollment (`-enroll`):** Supports `auto` (trust-on-first-use per-device token), `approve` (admin approval queue), or `off` (admin-issued tokens only). Client tokens are SHA-256 hashed at rest and scoped strictly to that device's rules and queries.
- See [SECURITY.md](SECURITY.md) for vulnerability reporting.

---

## Contributing

Contributions are welcome! Please read [CONTRIBUTING.md](CONTRIBUTING.md) before opening a pull request.
