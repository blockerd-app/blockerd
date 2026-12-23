import Foundation
import Network

/// Browses Bonjour (_blocker._tcp) and resolves each server to an http://ip:port address.
/// This runs inside the app: it does not need the helper.
final class Discovery {
    var onChange: (@MainActor ([FoundServer]) -> Void)?
    var onError: (@MainActor (String?) -> Void)?
    private var browser: NWBrowser?
    private var probes: [String: NWConnection] = [:]
    private var found: [String: FoundServer] = [:]

    func start() {
        stop()
        let params = NWParameters.tcp
        params.includePeerToPeer = true
        let b = NWBrowser(for: .bonjour(type: "_blocker._tcp", domain: nil), using: params)
        b.stateUpdateHandler = { [weak self] state in
            DispatchQueue.main.async {
                guard let self else { return }
                switch state {
                case .ready:
                    Task { @MainActor in self.onError?(nil) }
                case let .failed(err), let .waiting(err):
                    let msg = "Bonjour scan failed (\(err.localizedDescription)). Check System Settings → Privacy & Security → Local Network."
                    Task { @MainActor in self.onError?(msg) }
                default:
                    break
                }
            }
        }
        b.browseResultsChangedHandler = { [weak self] results, _ in
            let endpoints = results.map { $0.endpoint }
            DispatchQueue.main.async { self?.update(endpoints) }
        }
        b.start(queue: .main)
        browser = b
    }

    func stop() {
        browser?.cancel()
        browser = nil
        for (_, conn) in probes { conn.cancel() }
        probes.removeAll()
    }

    func restart() {
        stop()
        found.removeAll()
        publish()
        start()
    }

    private func update(_ endpoints: [NWEndpoint]) {
        var names = Set<String>()
        for ep in endpoints {
            if case let .service(name, _, _, _) = ep {
                names.insert(name)
                resolve(name, ep)
            }
        }
        let before = found.count
        found = found.filter { names.contains($0.key) }
        if found.count != before { publish() }
    }

    /// A short TCP connect tells us the service's current IP address and port.
    private func resolve(_ name: String, _ endpoint: NWEndpoint, ipv4Only: Bool = true) {
        guard probes[name] == nil else { return }
        let params = NWParameters.tcp
        params.includePeerToPeer = true
        if ipv4Only, let ip = params.defaultProtocolStack.internetProtocol as? NWProtocolIP.Options {
            ip.version = .v4
        }
        let conn = NWConnection(to: endpoint, using: params)
        probes[name] = conn
        var finished = false
        conn.stateUpdateHandler = { [weak self, weak conn] state in
            DispatchQueue.main.async {
                guard let self, let conn, !finished else { return }
                switch state {
                case .ready:
                    finished = true
                    if case let .hostPort(host, port)? = conn.currentPath?.remoteEndpoint {
                        var h = "\(host)"
                        if let i = h.firstIndex(of: "%") { h = String(h[..<i]) }
                        let hostPart = h.contains(":") ? "[\(h)]" : h
                        self.found[name] = FoundServer(name: name, api: "http://\(hostPart):\(port.rawValue)")
                        self.publish()
                    }
                    if self.probes[name] === conn { self.probes[name] = nil }
                    conn.cancel()
                case let .waiting(err):
                    if conn.currentPath?.unsatisfiedReason == .localNetworkDenied {
                        finished = true
                        if self.probes[name] === conn { self.probes[name] = nil }
                        conn.cancel()
                        Task { @MainActor in
                            self.onError?("Local Network access is blocked for Blocker (\(err.localizedDescription)). Enable Blocker in System Settings → Privacy & Security → Local Network, then reopen Blocker.")
                        }
                    }
                case .failed:
                    finished = true
                    if self.probes[name] === conn { self.probes[name] = nil }
                    conn.cancel()
                    if ipv4Only {
                        // Fall back to dual-stack if IPv4-only resolution failed
                        self.resolve(name, endpoint, ipv4Only: false)
                    }
                case .cancelled:
                    finished = true
                    if self.probes[name] === conn { self.probes[name] = nil }
                default:
                    break
                }
            }
        }
        conn.start(queue: .main)

        // Bound probe lifetime so a firewalled/unreachable service does not stick forever.
        DispatchQueue.main.asyncAfter(deadline: .now() + 4) { [weak self, weak conn] in
            guard let self, let conn, !finished else { return }
            finished = true
            if self.probes[name] === conn { self.probes[name] = nil }
            conn.cancel()
        }
    }

    private func publish() {
        let list = found.values.sorted { $0.name < $1.name }
        Task { @MainActor in self.onChange?(list) }
    }
}
