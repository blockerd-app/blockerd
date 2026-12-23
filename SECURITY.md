# Security Policy

## Reporting a Vulnerability

Please **do not** report security vulnerabilities through public GitHub issues.

Instead, email **security@blockerd.app** (or use GitHub Private Vulnerability Reporting on this repository) with:
- A clear description of the vulnerability and its potential impact.
- Steps to reproduce or a proof-of-concept.
- Affected version(s), platform, and deployment mode (`standalone` vs `server`).

We aim to acknowledge reports within **48 hours** and provide a fix timeline as quickly as possible.

## Security Model Notes

- **API Authentication:** When `-http` binds to a non-loopback address, `blockerd` automatically generates a random admin bearer token at `<data>/api-token` (mode `0600`) and enforces token authentication across the HTTP API.
- **Transport Encryption:** DNS queries can be encrypted in transit using DNS-over-HTTPS (both upstream and downstream via `-doh`). For network-exposed Admin Portals, place `blockerd` behind a TLS reverse proxy (Caddy, Nginx, Traefik) or keep it on a trusted LAN/VPN.
- **Local-First Privacy:** BlockerD Community Edition never transmits DNS query logs or browsing history to any third-party cloud.
