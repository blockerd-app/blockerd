# Contributing to BlockerD

Thank you for your interest in contributing to BlockerD! We welcome bug reports, documentation improvements, performance optimizations, and feature pull requests.

## Ways to Contribute

- **Report bugs:** Open an issue with your OS/architecture, BlockerD version (`blockerd -version` or `/api/discovery`), steps to reproduce, and relevant logs.
- **Suggest features:** Open a discussion or issue describing the use case before starting large changes.
- **Submit Pull Requests:** Small, focused PRs with tests are reviewed fastest.

## Local Development Setup

### Prerequisites
- Go 1.24+ (pure Go, `CGO_ENABLED=0` supported)
- Node.js 20+ and npm (for the embedded React portal in `web/`)
- Optional: Xcode + `xcodegen` for building the native macOS SwiftUI app (`macos/`)

### Running Locally

```bash
# Run the full Go test suite
make test

# Start the local dev daemon (DNS on 127.0.0.1:5300, Portal on http://127.0.0.1:8553)
make run-local

# In a second terminal, run Vite hot-reload for the React Web UI
make dev-web

# Test DNS resolution against your dev instance
dig @127.0.0.1 -p 5300 doubleclick.net
```

### Building Community Edition Binaries

```bash
# Build web UI + Go binary -> build.noindex/blockerd
make build

# Build headless Linux server packages (.deb, .rpm, .tar.gz)
make packagelinux-server
```

## Pull Request Checklist

- [ ] Code is formatted with `gofmt` / TypeScript passes `cd web && npm run build`.
- [ ] All tests pass (`go test -race ./...`).
- [ ] New behavior includes unit or integration tests.
- [ ] Changes keep core DNS latency and allocation budgets clean (`make bench`).
- [ ] No private keys, tokens, or personal domains/IPs are committed.

## License

By submitting a contribution to this repository, you agree that your contribution is licensed under the **Apache License 2.0** (see [LICENSE](LICENSE)).
