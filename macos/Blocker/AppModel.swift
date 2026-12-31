import CryptoKit
import ServiceManagement
import SwiftUI

enum NavigationSection: String, CaseIterable, Identifiable {
    case protection = "Protection"
    case dashboard = "Dashboard"
    case rules = "Rules"
    case servers = "Network & Servers"
    case settings = "Settings"

    var id: String {
        rawValue
    }

    var icon: String {
        switch self {
        case .protection: return "shield.checkered"
        case .dashboard: return "chart.bar.xaxis"
        case .rules: return "checklist"
        case .servers: return "network"
        case .settings: return "gearshape.2"
        }
    }
}

/// NetStatus shows PF rules are enabled or not,
/// System DNS updated or not, and optional remote DNS forwarding target
struct NetStatus: Decodable {
    let pf: Bool
    let pf_active: Bool
    let pf_port: Int
    let sysdns: Bool
    let remote_dns: String?
}

@MainActor
final class AppModel: ObservableObject {
    enum Link: Equatable { case none, connecting, ready, pending, unreachable, denied(String) }

    let pauses: [(String, Int)] = [("5 seconds", 5), ("10 seconds", 10), ("30 seconds", 30), ("1 minute", 60),
                                   ("5 minutes", 300), ("15 minutes", 900), ("30 minutes", 1800), ("Until I resume", 0)]

    @Published var netError: String?
    @Published var localNet: NetStatus?
    @Published var known: [KnownServer] = []
    @Published var selectedID: String?
    @Published var link: Link = .none
    @Published var info: DiscoveryInfo?
    @Published var blocking: BlockingState?
    @Published var rules: [RuleItem] = []
    @Published var summary: SummaryStats?
    @Published var recentBlocked: [RecentQuery] = []
    @Published var recentBlockedTotal: Int = 0
    @Published var flushNotice: String?
    @Published var helper: HelperStatus?
    @Published var helperNote = ""
    @Published var banner: String?
    @Published var pauseSeconds = 300
    @Published var dnsMethod = "auto" {
        didSet { defaults.set(dnsMethod, forKey: "dnsMethod") }
    }

    @Published var pfConflict: PFConflict?
    /// Extra ports to check on this Mac for servers Bonjour cannot see (containers, loopback-only servers). Editable in the UI.
    @Published var probePorts = "" {
        didSet { defaults.set(probePorts, forKey: "probePorts") }
    }

    @Published var discoveredServers: [FoundServer] = []
    @Published var isScanning = false
    @Published var selectedTab = 0
    @Published var selectedSection: NavigationSection = .protection
    @Published var rulesSearch = ""
    @Published var rulesFilterKind = "all" // all | deny | allow

    @Published var localState: LocalState = .checking
    @Published var localDaemonVersion: String?
    @Published var setupDismissed = false
    @Published var checkForUpdates: Bool = true {
        didSet {
            defaults.set(checkForUpdates, forKey: "checkForUpdates")
            if checkForUpdates {
                Task { await checkForUpdatesNow(force: false) }
            }
        }
    }
    @Published var latestAppVersion: String?
    @Published var latestDmgURL: URL?
    @Published var latestDmgSHA256: String?
    @Published var updateCheckedAt: Date?
    @Published var updateError: String?
    @Published var isCheckingUpdate = false
    @Published var isUpdatingApp = false
    @Published var updateProgress: Double?
    @Published var updateStatusMessage: String?
    @Published var dismissedUpdateVersion: String = "" {
        didSet { defaults.set(dismissedUpdateVersion, forKey: "dismissedUpdateVersion") }
    }
    @Published var copiedBrewUpgrade = false
    private var autoUpgradeAttempted = false
    private var lastUpdateCheck: Date?

    var canSelfUpdate: Bool {
        latestDmgURL != nil && (latestDmgSHA256?.count == 64)
    }

    var bundledAppVersion: String {
        (Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "")
            .trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var updateAvailable: Bool {
        guard let latest = latestAppVersion else { return false }
        return Self.isNewerVersion(latest, than: bundledAppVersion)
    }

    var showUpdateBanner: Bool {
        guard updateAvailable, let latest = latestAppVersion else { return false }
        return dismissedUpdateVersion != latest
    }

    var updateDownloadURL: URL {
        URL(string: "https://blockerd.app/#download-macos")!
    }

    var updateReleaseNotesURL: URL {
        if let latest = latestAppVersion, !latest.isEmpty {
            return URL(string: "https://github.com/blockerd-app/blockerd/releases/tag/v\(latest)")!
        }
        return URL(string: "https://github.com/blockerd-app/blockerd/releases")!
    }

    var daemonVersionMismatch: Bool {
        guard let running = localDaemonVersion?.trimmingCharacters(in: .whitespacesAndNewlines),
              !running.isEmpty, !bundledAppVersion.isEmpty else { return false }
        return running != bundledAppVersion
    }

    var filteredRules: [RuleItem] {
        rules.filter { r in
            let matchesSearch = rulesSearch.isEmpty || r.domain.localizedCaseInsensitiveContains(rulesSearch)
            let matchesFilter = rulesFilterKind == "all" || r.kind == rulesFilterKind
            return matchesSearch && matchesFilter
        }
    }

    var blockRulesCount: Int {
        rules.filter { $0.kind == "deny" }.count
    }

    var allowRulesCount: Int {
        rules.filter { $0.kind == "allow" }.count
    }

    private let discovery = Discovery()
    private var bonjourServers: [FoundServer] = []
    private var localServers: [FoundServer] = []
    private let defaults = UserDefaults.standard
    var clientID: String
    private var tick = 0
    private var busy = false

    private static func migrateLegacyDefaultsIfNeeded(into defaults: UserDefaults) {
        let sentinel = "migratedLegacyDefaultsV1"
        guard !defaults.bool(forKey: sentinel) else { return }
        defer { defaults.set(true, forKey: sentinel) }
        guard let legacy = UserDefaults(suiteName: "com.local.dnsfilter") else { return }
        for key in ["clientID", "servers", "selected", "dnsMethod", "probePorts"] {
            if defaults.object(forKey: key) == nil, let val = legacy.object(forKey: key) {
                defaults.set(val, forKey: key)
            }
        }
    }

    init() {
        Self.migrateLegacyDefaultsIfNeeded(into: defaults)
        if let id = defaults.string(forKey: "clientID") {
            clientID = id
        } else {
            let id = (0 ..< 8).map { _ in String(format: "%02x", Int.random(in: 0 ... 255)) }.joined()
            defaults.set(id, forKey: "clientID")
            clientID = id
        }
        if let d = defaults.data(forKey: "servers"), let k = try? JSONDecoder().decode([KnownServer].self, from: d) {
            known = k
        }
        selectedID = defaults.string(forKey: "selected")
        dnsMethod = defaults.string(forKey: "dnsMethod") ?? "auto"
        probePorts = defaults.string(forKey: "probePorts") ?? "8553"
        if defaults.object(forKey: "checkForUpdates") != nil {
            checkForUpdates = defaults.bool(forKey: "checkForUpdates")
        } else {
            checkForUpdates = true
        }
        dismissedUpdateVersion = defaults.string(forKey: "dismissedUpdateVersion") ?? ""
        discovery.onChange = { [weak self] list in
            guard let self else { return }
            self.bonjourServers = list
            self.rebuildDiscoveredServers()
            Task { await self.absorb(list, updateLocal: false) }
        }
        discovery.onError = { [weak self] msg in
            if let msg {
                self?.banner = msg
            }
        }
        Task {
            await startAsync()
        }
        NotificationCenter.default.addObserver(forName: NSApplication.didBecomeActiveNotification,
                                               object: nil, queue: .main)
        { [weak self] _ in
            Task { @MainActor in await self?.detectLocal() }
        }
    }

    // MARK: Derived state

    var server: KnownServer? {
        known.first { $0.id == selectedID }
    }

    var dnsOn: Bool {
        if isLocalServer {
            return localNet?.pf_active == true && (localNet?.remote_dns ?? "").isEmpty
        }
        if localNet != nil {
            return isForwardingToCurrentRemote
        }
        return helper?.enabled == true
    }

    var canToggleDNS: Bool {
        guard link == .ready else { return false }
        if isLocalServer {
            return localNet != nil
        }
        return localNet != nil || helper != nil
    }

    var currentRemoteDNSAddr: String? {
        guard !isLocalServer, let rawHost = URL(string: server?.api ?? "")?.host, !rawHost.isEmpty else {
            return nil
        }
        var host = rawHost
        if let idx = host.firstIndex(of: "%") {
            host = String(host[..<idx])
        }
        let port = info?.dns_port ?? 53
        return host.contains(":") ? "[\(host)]:\(port)" : "\(host):\(port)"
    }

    var usingLocalDaemonForward: Bool {
        !isLocalServer && localNet != nil
    }

    var isForwardingToCurrentRemote: Bool {
        guard !isLocalServer,
              let net = localNet, net.pf_active,
              let activeRemote = net.remote_dns, !activeRemote.isEmpty,
              let expected = currentRemoteDNSAddr
        else { return false }
        if activeRemote == expected {
            return true
        }
        if let sHost = URL(string: server?.api ?? "")?.host, !Self.isIPLiteral(sHost) {
            return activeRemote.hasSuffix(":\(info?.dns_port ?? 53)")
        }
        return false
    }

    private static func isIPLiteral(_ host: String) -> Bool {
        let stripped = host.trimmingCharacters(in: CharacterSet(charactersIn: "[]"))
        var v4 = in_addr()
        var v6 = in6_addr()
        return stripped.withCString { inet_pton(AF_INET, $0, &v4) == 1 || inet_pton(AF_INET6, $0, &v6) == 1 }
    }

    var healthy: Bool {
        link == .ready && dnsOn && blocking?.enabled == true
    }

    var linkText: String {
        switch link {
        case .none: return "No server found yet"
        case .connecting: return "Connecting…"
        case .ready: return "Connected"
        case .pending: return "Waiting for the admin to approve this Mac"
        case .unreachable: return "Server unreachable"
        case let .denied(why): return "Access denied: \(why)"
        }
    }

    var blockingCaption: String {
        guard link == .ready, let b = blocking else { return linkText }
        if b.enabled {
            return "On for this Mac"
        }
        if b.until > 0 {
            let t = Date(timeIntervalSince1970: Double(b.until) / 1000).formatted(date: .omitted, time: .standard)
            return "Paused until \(t)"
        }
        return "Paused until you turn it on"
    }

    var headline: String {
        guard let s = server else { return "No server found yet" }
        if link == .ready, !dnsOn {
            return "\(s.name): Connected (not routing DNS)"
        }
        return link == .ready ? "\(s.name): \(blockingCaption)" : "\(s.name): \(linkText)"
    }

    private func client() -> ServerClient? {
        guard let s = server else { return nil }
        return ServerClient(api: s.api, token: Keychain.get(s.id), clientID: clientID)
    }

    func persist() {
        if let d = try? JSONEncoder().encode(known) {
            defaults.set(d, forKey: "servers")
        }
        defaults.set(selectedID, forKey: "selected")
    }

    // MARK: Startup and polling

    private func startAsync() async {
        // Proactively mirror any legacy Keychain tokens into the upgrade-safe 0600 store
        // while this build's signature still has Keychain access.
        Keychain.migrateAll(known.map(\.id))
        discovery.start()
        await detectLocal()
        // After a Homebrew or DMG upgrade, the previous daemon binary can still be running in memory.
        // Auto-restart it once so the running daemon matches the newly installed BlockerD.app version.
        if daemonVersionMismatch, !autoUpgradeAttempted,
           Bundle.main.bundleURL.path.hasPrefix("/Applications/")
        {
            autoUpgradeAttempted = true
            await installHelperAsync(forceUpgrade: true)
        }
        Task {
            await checkForUpdatesNow(force: false)
        }
        Task {
            while true {
                await refresh()
                try? await Task.sleep(nanoseconds: 5_000_000_000)
            }
        }
    }

    private func isLoopback(_ api: String) -> Bool {
        let h = URL(string: api)?.host ?? ""
        return h == "127.0.0.1" || h == "localhost"
    }

    private func rebuildDiscoveredServers() {
        var seen = Set<String>()
        var merged: [FoundServer] = []
        for s in bonjourServers + localServers {
            if seen.insert(s.api).inserted {
                merged.append(s)
            }
        }
        discoveredServers = merged
    }

    /// Servers found by Bonjour or by probing this Mac are added to the list; the first becomes the selection.
    /// A server reachable on this Mac keeps its loopback address (stable across DHCP changes).
    private func absorb(_ list: [FoundServer], updateLocal: Bool = false) async {
        var verifiedLocal: [FoundServer] = []
        for f in list {
            let probe = ServerClient(api: f.api, token: nil, clientID: clientID)
            guard let d = try? await probe.discovery() else { continue }
            if updateLocal {
                verifiedLocal.append(FoundServer(name: d.name.isEmpty ? f.name : d.name, api: f.api))
            }
            let id = d.id ?? f.api
            var reconnect = false
            if let i = known.firstIndex(where: { $0.id == id }) {
                if known[i].api != f.api {
                    var replace = true
                    if isLoopback(known[i].api), !isLoopback(f.api) {
                        let old = ServerClient(api: known[i].api, token: nil, clientID: clientID)
                        replace = (try? await old.discovery()) == nil // keep loopback while it still answers
                    }
                    if replace {
                        known[i].api = f.api
                        reconnect = selectedID == id
                    }
                }
            } else {
                known.append(KnownServer(id: id, name: d.name, api: f.api))
            }
            persist()
            if selectedID == nil {
                select(id)
            } else if reconnect {
                Task { await connect() }
            }
        }
        if updateLocal {
            localServers = verifiedLocal
            rebuildDiscoveredServers()
        }
    }

    /// Finds servers Bonjour cannot see: a container with published ports (Docker Desktop) or
    /// a server bound to loopback on this Mac. Only /api/discovery is requested.
    private func probeLocal() async {
        var ports = Set(probePorts.split(whereSeparator: { ", ".contains($0) }).compactMap { Int($0) })
        for s in known where isLoopback(s.api) { // a server added on this Mac is remembered
            if let p = URL(string: s.api)?.port {
                ports.insert(p)
            }
        }
        await absorb(ports.sorted().map { FoundServer(name: "this Mac", api: "http://127.0.0.1:\($0)") }, updateLocal: true)
    }

    func refresh() async {
        if localState != .active || link == .unreachable {
            await detectLocal()
        }
        tick += 1
        if tick % 6 == 1 {
            await probeLocal()
        }
        if tick % 120 == 0 {
            Task { await checkForUpdatesNow(force: false) }
        }
        await refreshHelper()
        guard server != nil else { link = .none; return }
        switch link {
        case .ready:
            guard let c = client() else { return }
            if tick % 6 == 0 {
                _ = try? await c.send("/api/clients/heartbeat", method: "POST")
                if let d = try? await c.discovery(), d.dns_port != info?.dns_port {
                    info = d
                    await syncHelperTarget()
                }
            }
            await pull(c)
        case .denied:
            break // needs the user: a new token, or the admin re-allowing this Mac
        default:
            await connect() // none / connecting / pending / unreachable: keep trying
        }
    }

    func connect() async {
        guard !busy, let s = server else { return }
        busy = true
        defer { busy = false }
        link = .connecting
        var c = ServerClient(api: s.api, token: Keychain.get(s.id), clientID: clientID)
        do {
            let d = try await c.discovery()
            info = d
            if d.auth_required, (c.token ?? "").isEmpty {
                if let t = try await c.enroll() {
                    Keychain.set(s.id, t)
                    c.token = t
                } else {
                    link = .pending
                    return
                }
            }
            link = .ready
            banner = nil
            _ = try? await c.send("/api/clients/heartbeat", method: "POST")
            await pull(c)
            await syncHelperTarget()
        } catch {
            link = classify(error)
        }
    }

    private func classify(_ e: Error) -> Link {
        if let a = e as? APIError, [401, 403, 409].contains(a.status) {
            return .denied(a.errorDescription ?? "")
        }
        return .unreachable
    }

    private func pull(_ c: ServerClient) async {
        do {
            blocking = try await c.get(BlockingState.self, "/api/blocking?self=1")
            rules = try await c.get([RuleItem].self, "/api/rules")
        } catch {
            link = classify(error)
        }
        // Live activity cards (best-effort; /api/summary is admin-only so nil in client mode)
        summary = try? await c.get(SummaryStats.self, "/api/summary")
        if let page = try? await c.get(QueryPageResp.self, "/api/queries?blocked=1&limit=25") {
            // Deduplicate consecutive A/AAAA/HTTPS queries for the same domain so the
            // Recently Blocked card shows up to 5 distinct domains.
            var seen = Set<String>()
            var unique: [RecentQuery] = []
            for row in page.rows {
                let key = row.domain.lowercased()
                if seen.insert(key).inserted {
                    unique.append(row)
                    if unique.count == 5 { break }
                }
            }
            recentBlocked = unique
            recentBlockedTotal = page.total
        }
        // Local pf status piggybacks on the same poll. try? so a missing route
        // (older daemon) can never flip the link to unreachable.
        if isLocalServer {
            await refreshLocalNet(using: c)
        }
    }

    func flushCache() {
        Task {
            guard let c = client() else { return }
            do {
                _ = try await c.send("/api/cache/flush", method: "POST")
                flushNotice = "Cache flushed"
                try? await Task.sleep(nanoseconds: 2_500_000_000)
                if flushNotice == "Cache flushed" { flushNotice = nil }
            } catch {
                banner = error.localizedDescription
            }
        }
    }

    // MARK: Servers

    func select(_ id: String) {
        guard !id.isEmpty else { return }
        selectedID = id
        Task { await refreshLocalStatus() }
        blocking = nil
        rules = []
        summary = nil
        recentBlocked = []
        recentBlockedTotal = 0
        persist()
        Task { await connect() }
    }

    func addServer(url: String, token: String) {
        Task {
            var api = url.trimmingCharacters(in: .whitespaces)
            while api.hasSuffix("/") {
                api.removeLast()
            }
            if !api.lowercased().hasPrefix("http") {
                api = "http://" + api
            }
            do {
                let d = try await ServerClient(api: api, token: nil, clientID: clientID).discovery()
                let id = d.id ?? api
                if let i = known.firstIndex(where: { $0.id == id }) {
                    known[i].api = api
                } else {
                    known.append(KnownServer(id: id, name: d.name, api: api))
                }
                if !token.isEmpty {
                    Keychain.set(id, token)
                }
                banner = nil
                select(id)
            } catch {
                banner = "No Blocker server at \(api): \(error.localizedDescription)"
            }
        }
    }

    func scanNetwork() {
        isScanning = true
        discovery.restart()
        Task {
            await probeLocal()
            try? await Task.sleep(nanoseconds: 2_000_000_000)
            isScanning = false
        }
    }

    func useDiscoveredServer(_ found: FoundServer) {
        if let s = known.first(where: { $0.api == found.api }) {
            select(s.id)
        } else {
            addServer(url: found.api, token: "")
        }
    }

    @discardableResult
    func addManualServer(host: String, port: String = "", token: String = "") async -> Bool {
        var h = host.trimmingCharacters(in: .whitespacesAndNewlines)
        if h.isEmpty {
            banner = "Please enter an IP address or hostname"
            return false
        }
        if !h.lowercased().hasPrefix("http://") && !h.lowercased().hasPrefix("https://") {
            h = "http://" + h
        }
        guard var comp = URLComponents(string: h) else {
            banner = "Invalid address format"
            return false
        }
        let pTrimmed = port.trimmingCharacters(in: .whitespacesAndNewlines)
        if !pTrimmed.isEmpty, let p = Int(pTrimmed) {
            comp.port = p
        } else if comp.port == nil {
            comp.port = 8553
        }
        guard let finalURL = comp.url else {
            banner = "Invalid address URL"
            return false
        }
        var api = finalURL.absoluteString
        while api.hasSuffix("/") {
            api.removeLast()
        }

        do {
            let probe = ServerClient(api: api, token: nil, clientID: clientID)
            let d = try await probe.discovery()
            let id = d.id ?? api
            if let i = known.firstIndex(where: { $0.id == id }) {
                known[i].api = api
                known[i].name = d.name
            } else {
                known.append(KnownServer(id: id, name: d.name, api: api))
            }
            if !token.isEmpty {
                Keychain.set(id, token)
            }
            banner = nil
            persist()
            select(id)
            return true
        } catch {
            banner = "Unable to connect to Blocker service at \(api): \(error.localizedDescription)"
            return false
        }
    }

    func setToken(_ token: String) {
        guard let s = server else { return }
        Keychain.set(s.id, token)
        Task { await connect() }
    }

    func forget(_ id: String) {
        Keychain.set(id, nil)
        known.removeAll { $0.id == id }
        if selectedID == id {
            selectedID = known.first?.id; link = .none; blocking = nil; rules = []
        }
        persist()
        if selectedID != nil {
            Task { await connect() }
        }
    }

    func openAdminPortal() {
        if let s = server, let u = URL(string: s.api) {
            NSWorkspace.shared.open(u)
        }
    }

    // MARK: Blocking and rules (this Mac only)

    private func act(_ work: @escaping (ServerClient) async throws -> Void) {
        Task {
            guard let c = client() else { return }
            do { try await work(c); banner = nil } catch { banner = error.localizedDescription }
            if let c2 = client() {
                await pull(c2)
            }
        }
    }

    func setBlocking(_ on: Bool) {
        let secs = pauseSeconds
        act { c in _ = try await c.send("/api/blocking", method: "PUT", body: ["enabled": on, "seconds": on ? 0 : secs, "self": true]) }
    }

    func pause(_ seconds: Int) {
        act { c in _ = try await c.send("/api/blocking", method: "PUT", body: ["enabled": false, "seconds": seconds, "self": true]) }
    }

    func addRule(_ domain: String, kind: String) {
        act { c in _ = try await c.send("/api/rules", method: "POST", body: ["domain": domain, "kind": kind, "scope": "self"]) }
    }

    func removeRule(_ id: Int) {
        act { c in _ = try await c.send("/api/rules/\(id)", method: "DELETE") }
    }

    // MARK: Helper (only for "use this Mac's DNS")

    func localDaemonClient() -> ServerClient? {
        if let s = known.first(where: { isLoopback($0.api) }) {
            return ServerClient(api: s.api, token: Keychain.get(s.id), clientID: clientID)
        }
        return nil
    }

    func refreshLocalNet(using given: ServerClient? = nil) async {
        guard let c = given ?? (isLocalServer ? client() : localDaemonClient()) else {
            localNet = nil
            netError = "no local server found"
            return
        }
        do {
            localNet = try await c.get(NetStatus.self, "/api/pfstatus")
            netError = nil
        } catch {
            localNet = nil
            netError = String(describing: error)
            print("pfstatus failed:", error)
        }
        helperNote = localPFNote(localNet)
    }

    func refreshLocalStatus() async {
        if let c = isLocalServer ? client() : localDaemonClient() {
            await refreshLocalNet(using: c)
        }
    }

    var isLocalServer: Bool {
        guard let host = URL(string: server?.api ?? "")?.host else { return true }
        return host == "127.0.0.1" || host == "localhost" || host == "::1"
    }

    func refreshHelper() async {
        // Local server: pf handles port 53, there is no relay.
        // pull() owns localNet while the link is ready; just clear stale values otherwise.
        if isLocalServer {
            helper = nil
            if link != .ready {
                localNet = nil
                netError = nil
                helperNote = ""
            }
            return
        }

        // Remote server: prefer the local Blocker daemon's built-in remote DNS forwarding
        // when it is running (it already owns pf port-53 interception on this Mac).
        if let lc = localDaemonClient() {
            await refreshLocalNet(using: lc)
        } else if let found = await discoverLocal() {
            let id = found.info.id ?? found.api
            let lc = ServerClient(api: found.api, token: Keychain.get(id), clientID: clientID)
            await refreshLocalNet(using: lc)
        } else {
            localNet = nil
        }

        if localNet != nil {
            helper = nil
            netError = nil
            return
        }

        // Fallback when local blockerd is not running: optional standalone relay helper.
        netError = nil
        do {
            helper = try JSONDecoder().decode(HelperStatus.self, from: await HelperClient.request("/relay/status"))
            helperNote = ""
        } catch {
            helper = nil
            helperNote = FileManager.default.fileExists(atPath: HelperClient.dir + "/relay.info")
                ? "The relay helper is not responding."
                : "The local Blocker service is not running."
        }
    }

    var showHelperBanner: Bool {
        isLocalServer ? (link != .ready || localNet == nil) : (localNet == nil && helper == nil)
    }

    var showInstallButton: Bool {
        isLocalServer ? (link == .none || link == .unreachable) : (localNet == nil && helper == nil)
    }

    var helperHint: String {
        if !helperNote.isEmpty {
            return helperNote
        }
        guard isLocalServer else { return "Start the local Blocker service to route this Mac's DNS to the selected server." }
        switch link {
        case .none, .unreachable: return "The Blocker service is not running. Install or start the helper daemon."
        case .connecting: return "Connecting to the Blocker service…"
        default: return "Blocker is running, but its network status is unavailable."
        }
    }

    private func localPFNote(_ st: NetStatus?) -> String {
        guard let st else { return "" }
        switch (st.pf, st.pf_active) {
        case (true, true):
            if let remote = st.remote_dns, !remote.isEmpty {
                return "Forwarding DNS via pf (port 53 → \(remote)). System DNS settings are unchanged."
            }
            return "Intercepting DNS with pf (port 53 → \(st.pf_port)). System DNS settings are unchanged."
        case (true, false): return "pf interception is enabled but the rule is not loaded."
        case (false, _): return "pf interception is off. Blocker is not receiving DNS queries."
        }
    }

    func syncHelperTarget() async {
        // Keep local blockerd's remote_dns in sync with the selected server whenever local pf is active.
        if let lc = isLocalServer ? client() : localDaemonClient() {
            await refreshLocalNet(using: lc)
            if let st = localNet {
                if isLocalServer {
                    if let r = st.remote_dns, !r.isEmpty {
                        await setNetwork(remoteDNS: "")
                    }
                } else if st.pf_active, let remoteAddr = currentRemoteDNSAddr, !isForwardingToCurrentRemote {
                    await setNetwork(pf: true, sysdns: false, remoteDNS: remoteAddr)
                    if localNet?.pf_active == true, (localNet?.remote_dns ?? "").isEmpty {
                        banner = "Local Blocker daemon needs to be updated to forward DNS to \(server?.name ?? remoteAddr). Reinstall the macOS Blocker package."
                    }
                }
            }
        }
        guard helper != nil, let s = server else { return }
        _ = try? await HelperClient.request("/relay/target", method: "POST", body: ["api": s.api])
    }

    func setDNS(_ on: Bool, takeover: Bool = false) {
        // Local server: ask local blockerd (root) to toggle pf and clear any remote_dns forwarding.
        if isLocalServer {
            Task { await setNetwork(pf: on, sysdns: false, remoteDNS: "") }
            return
        }
        // Remote server with local blockerd running: forward intercepted port-53 queries to the remote server.
        if localNet != nil {
            if on {
                guard let remoteAddr = currentRemoteDNSAddr else {
                    banner = "Unable to determine DNS address for the selected server."
                    return
                }
                Task {
                    await setNetwork(pf: true, sysdns: false, remoteDNS: remoteAddr)
                    if localNet?.pf_active == true, (localNet?.remote_dns ?? "").isEmpty {
                        banner = "Local Blocker daemon needs to be updated to forward DNS to \(server?.name ?? remoteAddr). Reinstall the macOS Blocker package."
                    }
                }
            } else {
                Task { await setNetwork(pf: false, sysdns: false, remoteDNS: "") }
            }
            return
        }
        // Fallback when local blockerd is not running: legacy relay helper.
        Task {
            do {
                if on {
                    await syncHelperTarget()
                }
                let body: [String: Any]? = on ? ["mode": dnsMethod, "takeover": takeover] : nil
                _ = try await HelperClient.request(on ? "/relay/enable" : "/relay/disable", method: "POST", body: body)
                banner = nil
            } catch let e as APIError where e.status == 409 {
                if let d = e.message.data(using: .utf8), let c = try? JSONDecoder().decode(PFConflict.self, from: d) {
                    pfConflict = c
                } else {
                    banner = e.errorDescription
                }
            } catch {
                banner = error.localizedDescription
            }
            await refreshHelper()
        }
    }

    func confirmPF() {
        pfConflict = nil
        setDNS(true, takeover: true)
    }

    var pfConflictText: String {
        guard let c = pfConflict else { return "" }
        let rules = c.rules.map { "• \($0.rule)\n   (\($0.anchor))" }.joined(separator: "\n")
        if c.editable {
            return "These rules already redirect port 53:\n\n\(rules)\n\nUpdate them to use port \(c.port)? Only the target port changes. Your originals are saved and put back when you turn this off."
        }
        return "These rules are in /etc/pf.conf, so Blocker cannot change them:\n\n\(rules)\n\nRemove them or move them into a pf anchor, or choose the Forwarder method."
    }

    func setNetwork(pf: Bool? = nil, sysdns: Bool? = nil, remoteDNS: String? = nil) async {
        guard let c = isLocalServer ? client() : localDaemonClient() else { return }
        var body: [String: Any] = [:]
        if let pf {
            body["pf"] = pf
        }
        if let sysdns {
            body["sysdns"] = sysdns
        }
        if let remoteDNS {
            body["remote_dns"] = remoteDNS
        }
        do {
            _ = try await c.send("/api/network", method: "POST", body: body)
            banner = nil
        } catch {
            banner = "Could not change network settings: \(error.localizedDescription)"
        }
        await refreshLocalNet(using: c)
    }

    func stopProtection() {
        Task { await setNetwork(pf: false, sysdns: false) }
    }

    func startProtection() {
        Task { await setNetwork(pf: true, sysdns: false) }
    }

    func installHelper(forceUpgrade: Bool = false) {
        Task { await installHelperAsync(forceUpgrade: forceUpgrade) }
    }

    func daemonResponds() async -> Bool {
        await discoverLocal() != nil
    }

    @MainActor
    func installHelperAsync(forceUpgrade: Bool = false) async {
        let appPath = Bundle.main.bundleURL.path
        if appPath.hasPrefix("/Volumes/") || appPath.contains("/AppTranslocation/") {
            banner = "Move BlockerD.app into /Applications first, open it from there, then click Start service."
            return
        }

        let blockerdURL = Bundle.main.bundleURL
            .appendingPathComponent("Contents/MacOS/blockerd-daemon")
        guard FileManager.default.isExecutableFile(atPath: blockerdURL.path) else {
            banner = "The bundled blockerd binary was not found inside BlockerD.app."
            return
        }

        // If the daemon is already up AND matches this app's version, refresh and return.
        // If the version differs (e.g. after Homebrew / DMG upgrade), proceed to restart it.
        if !forceUpgrade, let found = await discoverLocal() {
            let running = found.info.version?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if bundledAppVersion.isEmpty || running == bundledAppVersion {
                await detectLocal()
                await syncHelperTarget()
                banner = nil
                return
            }
        }

        // Ad-hoc signed beta builds (no Apple Team ID) cannot register SMAppService daemons on macOS 13+.
        // Install a standard root LaunchDaemon via macOS administrator prompt instead.
        guard Self.appHasTeamIdentifier() else {
            await installDaemonPrivileged(blockerdPath: blockerdURL.path)
            return
        }

        let plistName = "app.blockerd.service.plist"
        let plistURL = Bundle.main.bundleURL
            .appendingPathComponent("Contents/Library/LaunchDaemons/\(plistName)")
        guard FileManager.default.fileExists(atPath: plistURL.path) else {
            await installDaemonPrivileged(blockerdPath: blockerdURL.path)
            return
        }

        let svc = SMAppService.daemon(plistName: plistName)

        // Registered and approved, but launchd may have dropped the job: reload it
        if svc.status == .enabled {
            try? await svc.unregister()
            try? await Task.sleep(nanoseconds: 1_500_000_000)
        }

        // On a fresh install (or after upgrading the app bundle), SMAppService.status
        // can report .notFound when backgroundtaskmanagementd has no BTM record yet.
        // Calling register() creates the record and starts or requests approval.
        do {
            if svc.status != .enabled, svc.status != .requiresApproval {
                try svc.register()
            }
        } catch {
            let e = error as NSError
            let st = svc.status
            if st != .enabled, st != .requiresApproval, e.code != 1 { // 1 = already registered / requires approval
                // Fall back to standard root LaunchDaemon install when SMAppService rejects the bundle.
                await installDaemonPrivileged(blockerdPath: blockerdURL.path)
                return
            }
        }

        switch svc.status {
        case .enabled:
            banner = "Starting helper…"
            var up = false
            for _ in 0 ..< 15 { // up to ~15 s
                if await daemonResponds() {
                    up = true
                    await detectLocal()
                    await syncHelperTarget()
                    break
                }
                try? await Task.sleep(nanoseconds: 1_000_000_000)
            }
            if up {
                banner = nil
            } else {
                // If SMAppService reports enabled but launchd didn't start the helper, fall back cleanly.
                await installDaemonPrivileged(blockerdPath: blockerdURL.path)
            }
        case .requiresApproval:
            banner = "Approve the helper in System Settings → Login Items."
            SMAppService.openSystemSettingsLoginItems()
        default:
            await installDaemonPrivileged(blockerdPath: blockerdURL.path)
        }
    }

    // MARK: Release Update Checker

    private struct UpdateManifest: Decodable {
        struct FileInfo: Decodable {
            let name: String?
            let url: String
            let sha256: String
        }
        struct Files: Decodable {
            let macos_dmg: FileInfo?
        }
        let version: String
        let base_url: String?
        let files: Files?
    }

    func checkForUpdatesNow(force: Bool = true) async {
        if !force {
            guard checkForUpdates, !isCheckingUpdate else { return }
            let ttl: TimeInterval = (updateError == nil) ? 86_400 : 3_600
            if let last = lastUpdateCheck, Date().timeIntervalSince(last) < ttl {
                return
            }
        }
        guard !isCheckingUpdate else { return }
        isCheckingUpdate = true
        defer { isCheckingUpdate = false }

        let urlStr = ProcessInfo.processInfo.environment["BLOCKERD_UPDATE_URL"]?.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let url = URL(string: (urlStr?.isEmpty == false ? urlStr! : "https://downloads.blockerd.app/latest/latest.json")) else {
            return
        }
        var req = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 8)
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        req.setValue("BlockerD-macOS/\(bundledAppVersion)", forHTTPHeaderField: "User-Agent")

        do {
            let (data, resp) = try await URLSession.shared.data(for: req)
            if let http = resp as? HTTPURLResponse, http.statusCode != 200 {
                lastUpdateCheck = Date()
                updateCheckedAt = lastUpdateCheck
                updateError = "HTTP \(http.statusCode)"
                return
            }
            let manifest = try JSONDecoder().decode(UpdateManifest.self, from: data)
            let cleaned = manifest.version.trimmingCharacters(in: .whitespacesAndNewlines)
                .replacingOccurrences(of: #"^v"#, with: "", options: .regularExpression)
            lastUpdateCheck = Date()
            updateCheckedAt = lastUpdateCheck
            if cleaned.isEmpty {
                updateError = "Invalid update manifest"
                return
            }
            latestAppVersion = cleaned
            if let dmg = manifest.files?.macos_dmg,
               let dmgURL = URL(string: dmg.url.trimmingCharacters(in: .whitespacesAndNewlines)) {
                latestDmgURL = dmgURL
                latestDmgSHA256 = dmg.sha256.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            } else {
                latestDmgURL = nil
                latestDmgSHA256 = nil
            }
            updateError = nil
            if force {
                dismissedUpdateVersion = ""
            }
        } catch {
            lastUpdateCheck = Date()
            updateCheckedAt = lastUpdateCheck
            updateError = error.localizedDescription
        }
    }

    func installUpdateNow() async {
        guard !isUpdatingApp else { return }
        isUpdatingApp = true
        updateError = nil
        updateProgress = nil
        updateStatusMessage = "Preparing update…"

        var succeeded = false
        defer {
            if !succeeded {
                isUpdatingApp = false
                updateProgress = nil
                updateStatusMessage = nil
            }
        }

        if latestDmgURL == nil || (latestDmgSHA256?.count ?? 0) != 64 {
            await checkForUpdatesNow(force: true)
        }
        guard let targetVersion = latestAppVersion,
              let dmgURL = latestDmgURL,
              let expectedSHA = latestDmgSHA256, expectedSHA.count == 64 else {
            updateError = "Update package metadata unavailable; please download manually."
            return
        }

        let customFeed = ProcessInfo.processInfo.environment["BLOCKERD_UPDATE_URL"]?.isEmpty == false
        if !customFeed {
            guard dmgURL.scheme == "https", dmgURL.host == "downloads.blockerd.app" else {
                updateError = "Refusing untrusted update URL."
                return
            }
        }

        // Preserve every known server token in the upgrade-safe 0600 store before replacing the binary.
        Keychain.migrateAll(known.map(\.id))

        let fm = FileManager.default
        let tmpDir = fm.temporaryDirectory.appendingPathComponent("blockerd-update-\(UUID().uuidString)", isDirectory: true)
        let dmgFile = tmpDir.appendingPathComponent("BlockerD-macos-universal.dmg")
        let mountDir = tmpDir.appendingPathComponent("mnt", isDirectory: true)
        let stagedApp = tmpDir.appendingPathComponent("BlockerD.app", isDirectory: true)
        let scriptFile = tmpDir.appendingPathComponent("apply-update.sh")

        var mounted = false
        do {
            try fm.createDirectory(at: tmpDir, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
            try fm.createDirectory(at: mountDir, withIntermediateDirectories: true)

            updateStatusMessage = "Downloading BlockerD v\(targetVersion)…"
            try await Self.downloadUpdateFile(
                from: dmgURL,
                to: dmgFile,
                userAgent: "BlockerD-macOS/\(bundledAppVersion)",
                onProgress: { [weak self] frac in
                    Task { @MainActor in
                        self?.updateProgress = frac
                    }
                }
            )

            updateProgress = nil
            updateStatusMessage = "Verifying SHA-256 checksum…"
            let actualSHA = try await Self.sha256File(at: dmgFile)
            guard actualSHA == expectedSHA else {
                throw NSError(domain: "BlockerUpdater", code: 2,
                              userInfo: [NSLocalizedDescriptionKey: "SHA-256 checksum mismatch — update aborted."])
            }

            updateStatusMessage = "Extracting BlockerD v\(targetVersion)…"
            try await Self.runSubprocess("/usr/bin/hdiutil",
                                         args: ["attach", dmgFile.path, "-nobrowse", "-readonly", "-noverify", "-mountpoint", mountDir.path])
            mounted = true

            let srcApp = mountDir.appendingPathComponent("BlockerD.app", isDirectory: true)
            guard fm.fileExists(atPath: srcApp.path) else {
                throw NSError(domain: "BlockerUpdater", code: 3,
                              userInfo: [NSLocalizedDescriptionKey: "BlockerD.app not found inside update image."])
            }
            try await Self.runSubprocess("/usr/bin/ditto", args: [srcApp.path, stagedApp.path])
            try? await Self.runSubprocess("/usr/bin/hdiutil", args: ["detach", mountDir.path, "-quiet"])
            mounted = false

            // Validate bundle identifier before swapping.
            let plistURL = stagedApp.appendingPathComponent("Contents/Info.plist")
            guard let plist = NSDictionary(contentsOf: plistURL),
                  (plist["CFBundleIdentifier"] as? String) == "app.blockerd" else {
                throw NSError(domain: "BlockerUpdater", code: 4,
                              userInfo: [NSLocalizedDescriptionKey: "Invalid BlockerD app bundle in update."])
            }
            try? await Self.runSubprocess("/usr/bin/xattr", args: ["-dr", "com.apple.quarantine", stagedApp.path])
            try? fm.removeItem(at: dmgFile)

            let targetPath = Self.resolveUpdateTargetPath()
            let script = """
            #!/bin/sh
            set -eu
            OLD_PID="$1"
            STAGED="$2"
            TARGET="$3"
            TMPDIR_PATH="$4"
            LAUNCH_USER="$5"
            BACKUP="${TARGET}.update-backup"

            i=0
            while kill -0 "$OLD_PID" 2>/dev/null && [ "$i" -lt 150 ]; do
              sleep 0.1
              i=$((i + 1))
            done

            rm -rf "$BACKUP"
            if [ -d "$TARGET" ]; then
              mv "$TARGET" "$BACKUP"
            fi
            if mv "$STAGED" "$TARGET"; then
              rm -rf "$BACKUP"
            else
              if [ -d "$BACKUP" ] && [ ! -d "$TARGET" ]; then
                mv "$BACKUP" "$TARGET"
              fi
              exit 1
            fi

            /usr/bin/xattr -dr com.apple.quarantine "$TARGET" 2>/dev/null || true
            if [ "$(id -u)" -eq 0 ] && [ -n "$LAUNCH_USER" ]; then
              /usr/bin/sudo -u "$LAUNCH_USER" /usr/bin/open -n "$TARGET"
            else
              /usr/bin/open -n "$TARGET"
            fi
            rm -rf "$TMPDIR_PATH"
            """
            try script.write(to: scriptFile, atomically: true, encoding: .utf8)
            try fm.setAttributes([.posixPermissions: 0o700], ofItemAtPath: scriptFile.path)

            updateStatusMessage = "Installing & relaunching…"
            let pidStr = String(ProcessInfo.processInfo.processIdentifier)
            let user = NSUserName()
            let parentDir = URL(fileURLWithPath: targetPath).deletingLastPathComponent().path
            let canWriteDirect = fm.isWritableFile(atPath: parentDir) &&
                (!fm.fileExists(atPath: targetPath) || fm.isWritableFile(atPath: targetPath))

            if canWriteDirect {
                try Self.launchDetachedUpdater(script: scriptFile.path,
                                               args: [pidStr, stagedApp.path, targetPath, tmpDir.path, user])
            } else {
                try await Self.launchPrivilegedUpdater(script: scriptFile.path,
                                                       args: [pidStr, stagedApp.path, targetPath, tmpDir.path, user])
            }

            succeeded = true
            // Give the detached script a brief moment to spawn, then quit so it swaps & relaunches cleanly.
            try? await Task.sleep(nanoseconds: 250_000_000)
            NSApp.terminate(nil)
        } catch {
            if mounted {
                try? await Self.runSubprocess("/usr/bin/hdiutil", args: ["detach", mountDir.path, "-quiet", "-force"])
            }
            try? fm.removeItem(at: tmpDir)
            updateError = error.localizedDescription
        }
    }

    private static func downloadUpdateFile(
        from url: URL,
        to destination: URL,
        userAgent: String,
        onProgress: @escaping @Sendable (Double?) -> Void
    ) async throws {
        var lastError: Error?
        var resumeData: Data?
        for attempt in 1 ... 3 {
            do {
                try await UpdateFileDownloader.download(
                    url: url,
                    destination: destination,
                    userAgent: userAgent,
                    resumeData: resumeData,
                    onProgress: onProgress
                )
                return
            } catch let err as NSError {
                lastError = err
                if let rd = err.userInfo[NSURLSessionDownloadTaskResumeData] as? Data {
                    resumeData = rd
                } else {
                    resumeData = nil
                }
                let transient = err.domain == NSURLErrorDomain && (
                    err.code == NSURLErrorNetworkConnectionLost ||
                    err.code == NSURLErrorTimedOut ||
                    err.code == NSURLErrorCannotConnectToHost ||
                    err.code == NSURLErrorDNSLookupFailed
                )
                if !transient || attempt == 3 {
                    throw err
                }
                try? await Task.sleep(nanoseconds: UInt64(attempt) * 1_000_000_000)
            }
        }
        throw lastError ?? NSError(domain: "BlockerUpdater", code: -1,
                                   userInfo: [NSLocalizedDescriptionKey: "Download failed."])
    }

    private static func sha256File(at url: URL) async throws -> String {
        try await withCheckedThrowingContinuation { cont in
            DispatchQueue.global(qos: .userInitiated).async {
                do {
                    let handle = try FileHandle(forReadingFrom: url)
                    defer { try? handle.close() }
                    var hasher = SHA256()
                    while true {
                        let data = try handle.read(upToCount: 262_144) ?? Data()
                        if data.isEmpty { break }
                        hasher.update(data: data)
                    }
                    let hex = hasher.finalize().map { String(format: "%02x", $0) }.joined()
                    cont.resume(returning: hex)
                } catch {
                    cont.resume(throwing: error)
                }
            }
        }
    }

    private static func resolveUpdateTargetPath() -> String {
        let current = Bundle.main.bundleURL.standardizedFileURL.path
        let userApps = (NSHomeDirectory() as NSString).appendingPathComponent("Applications") + "/"
        if current.hasSuffix(".app"),
           !current.hasPrefix("/Volumes/"),
           !current.contains("/AppTranslocation/"),
           (current.hasPrefix("/Applications/") || current.hasPrefix(userApps)) {
            return current
        }
        return "/Applications/BlockerD.app"
    }

    private static func runSubprocess(_ path: String, args: [String]) async throws {
        try await withCheckedThrowingContinuation { cont in
            DispatchQueue.global(qos: .userInitiated).async {
                let proc = Process()
                proc.executableURL = URL(fileURLWithPath: path)
                proc.arguments = args
                let errPipe = Pipe()
                proc.standardOutput = FileHandle.nullDevice
                proc.standardError = errPipe
                do {
                    try proc.run()
                    proc.waitUntilExit()
                    if proc.terminationStatus == 0 {
                        cont.resume()
                    } else {
                        let msg = String(data: errPipe.fileHandleForReading.readDataToEndOfFile(), encoding: .utf8)?
                            .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                        cont.resume(throwing: NSError(
                            domain: "BlockerUpdater",
                            code: Int(proc.terminationStatus),
                            userInfo: [NSLocalizedDescriptionKey: msg.isEmpty ? "\(URL(fileURLWithPath: path).lastPathComponent) exited with status \(proc.terminationStatus)" : msg]
                        ))
                    }
                } catch {
                    cont.resume(throwing: error)
                }
            }
        }
    }

    private static func shellQuote(_ s: String) -> String {
        "'" + s.replacingOccurrences(of: "'", with: "'\\''") + "'"
    }

    private static func launchDetachedUpdater(script: String, args: [String]) throws {
        let cmd = (["/usr/bin/nohup", "/bin/sh", script] + args).map(shellQuote).joined(separator: " ") +
            " >/tmp/blockerd-updater.log 2>&1 </dev/null &"
        let proc = Process()
        proc.executableURL = URL(fileURLWithPath: "/bin/sh")
        proc.arguments = ["-c", cmd]
        proc.standardOutput = FileHandle.nullDevice
        proc.standardError = FileHandle.nullDevice
        try proc.run()
        proc.waitUntilExit()
    }

    private static func launchPrivilegedUpdater(script: String, args: [String]) async throws {
        let innerCmd = (["/usr/bin/nohup", "/bin/sh", script] + args).map(shellQuote).joined(separator: " ") +
            " >/tmp/blockerd-updater.log 2>&1 </dev/null &"
        let escaped = innerCmd
            .replacingOccurrences(of: "\\", with: "\\\\")
            .replacingOccurrences(of: "\"", with: "\\\"")
        let appleScript = "do shell script \"\(escaped)\" with administrator privileges"
        try await runSubprocess("/usr/bin/osascript", args: ["-e", appleScript])
    }

    func dismissUpdate() {
        if let latest = latestAppVersion {
            dismissedUpdateVersion = latest
        }
    }

    func openUpdateDownload() {
        NSWorkspace.shared.open(updateDownloadURL)
    }

    func openUpdateReleaseNotes() {
        NSWorkspace.shared.open(updateReleaseNotesURL)
    }

    func copyBrewUpgradeCommand() {
        let pb = NSPasteboard.general
        pb.clearContents()
        pb.setString("brew upgrade --cask blockerd-app/tap/blockerd", forType: .string)
        copiedBrewUpgrade = true
        Task {
            try? await Task.sleep(nanoseconds: 2_500_000_000)
            copiedBrewUpgrade = false
        }
    }

    static func isNewerVersion(_ candidate: String, than current: String) -> Bool {
        let cur = current.trimmingCharacters(in: .whitespacesAndNewlines)
            .replacingOccurrences(of: #"^v"#, with: "", options: .regularExpression)
        let cand = candidate.trimmingCharacters(in: .whitespacesAndNewlines)
            .replacingOccurrences(of: #"^v"#, with: "", options: .regularExpression)
        guard !cur.isEmpty, cur != "dev", cur != "0.0.0-dev", !cand.isEmpty else { return false }
        guard let pa = parseSemVer(cand), let pb = parseSemVer(cur) else { return false }
        for i in 0 ..< 3 {
            if pa.core[i] != pb.core[i] { return pa.core[i] > pb.core[i] }
        }
        if pa.pre.isEmpty && pb.pre.isEmpty { return false }
        if pa.pre.isEmpty { return true }
        if pb.pre.isEmpty { return false }
        let n = min(pa.pre.count, pb.pre.count)
        for i in 0 ..< n {
            let ai = pa.pre[i], bi = pb.pre[i]
            if ai == bi { continue }
            if let an = Int(ai), let bn = Int(bi) { return an > bn }
            if Int(ai) != nil { return false }
            if Int(bi) != nil { return true }
            return ai > bi
        }
        return pa.pre.count > pb.pre.count
    }

    private static func parseSemVer(_ raw: String) -> (core: [Int], pre: [String])? {
        var s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        if s.hasPrefix("v") { s.removeFirst() }
        if let plus = s.firstIndex(of: "+") { s = String(s[..<plus]) }
        var prePart = ""
        if let dash = s.firstIndex(of: "-") {
            prePart = String(s[s.index(after: dash)...])
            s = String(s[..<dash])
        }
        let parts = s.split(separator: ".")
        guard parts.count == 2 || parts.count == 3 else { return nil }
        var core = [0, 0, 0]
        for (i, p) in parts.enumerated() {
            guard let n = Int(p), n >= 0 else { return nil }
            core[i] = n
        }
        let pre = prePart.isEmpty ? [] : prePart.split(separator: ".").map(String.init)
        return (core, pre)
    }
}

/// Streams a release DMG directly to disk off the main thread using native URLSessionDownloadTask
/// so large downloads run at full wire speed without stalling the main actor or HTTP/2 receive window.
private final class UpdateFileDownloader: NSObject, URLSessionDownloadDelegate, @unchecked Sendable {
    private let destination: URL
    private let onProgress: @Sendable (Double?) -> Void
    private let lock = NSLock()
    private var continuation: CheckedContinuation<Void, Error>?
    private var moveError: Error?
    private var lastProgressReport = Date.distantPast

    private init(destination: URL, onProgress: @escaping @Sendable (Double?) -> Void) {
        self.destination = destination
        self.onProgress = onProgress
    }

    static func download(
        url: URL,
        destination: URL,
        userAgent: String,
        resumeData: Data?,
        onProgress: @escaping @Sendable (Double?) -> Void
    ) async throws {
        let cfg = URLSessionConfiguration.ephemeral
        cfg.timeoutIntervalForRequest = 60
        cfg.timeoutIntervalForResource = 600
        cfg.waitsForConnectivity = true
        cfg.requestCachePolicy = .reloadIgnoringLocalCacheData
        cfg.httpAdditionalHeaders = ["User-Agent": userAgent]

        let delegate = UpdateFileDownloader(destination: destination, onProgress: onProgress)
        let queue = OperationQueue()
        queue.maxConcurrentOperationCount = 1
        let session = URLSession(configuration: cfg, delegate: delegate, delegateQueue: queue)

        try await withCheckedThrowingContinuation { (cont: CheckedContinuation<Void, Error>) in
            delegate.setContinuation(cont)
            let task: URLSessionDownloadTask
            if let resumeData {
                task = session.downloadTask(withResumeData: resumeData)
            } else {
                var req = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 60)
                req.setValue(userAgent, forHTTPHeaderField: "User-Agent")
                task = session.downloadTask(with: req)
            }
            task.resume()
            session.finishTasksAndInvalidate()
        }
    }

    private func setContinuation(_ cont: CheckedContinuation<Void, Error>) {
        lock.lock()
        continuation = cont
        lock.unlock()
    }

    private func finish(_ result: Result<Void, Error>) {
        lock.lock()
        let cont = continuation
        continuation = nil
        lock.unlock()
        cont?.resume(with: result)
    }

    func urlSession(
        _ session: URLSession,
        downloadTask: URLSessionDownloadTask,
        didWriteData bytesWritten: Int64,
        totalBytesWritten: Int64,
        totalBytesExpectedToWrite: Int64
    ) {
        let now = Date()
        guard now.timeIntervalSince(lastProgressReport) >= 0.08 || totalBytesWritten == totalBytesExpectedToWrite else {
            return
        }
        lastProgressReport = now
        if totalBytesExpectedToWrite > 0 {
            onProgress(min(1.0, Double(totalBytesWritten) / Double(totalBytesExpectedToWrite)))
        } else {
            onProgress(nil)
        }
    }

    func urlSession(_ session: URLSession, downloadTask: URLSessionDownloadTask, didFinishDownloadingTo location: URL) {
        if let http = downloadTask.response as? HTTPURLResponse, http.statusCode != 200 {
            moveError = NSError(
                domain: "BlockerUpdater",
                code: http.statusCode,
                userInfo: [NSLocalizedDescriptionKey: "Download failed (HTTP \(http.statusCode))."]
            )
            return
        }
        let fm = FileManager.default
        do {
            try? fm.removeItem(at: destination)
            try fm.moveItem(at: location, to: destination)
            try? fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: destination.path)
            onProgress(1.0)
        } catch {
            moveError = error
        }
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
        if let error {
            finish(.failure(error))
        } else if let moveError {
            finish(.failure(moveError))
        } else {
            finish(.success(()))
        }
    }
}
