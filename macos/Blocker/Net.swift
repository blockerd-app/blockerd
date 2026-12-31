import CryptoKit
import Foundation
import IOKit
import Security

struct DiscoveryInfo: Decodable {
    var id: String?
    var name: String
    var version: String?
    var dns_port: Int
    var auth_required: Bool
    var enroll: String?
}
struct BlockingState: Decodable { var enabled: Bool; var until: Int64 }
struct RuleItem: Decodable, Identifiable { var id: Int; var domain: String; var kind: String; var global: Bool }
struct SummaryStats: Decodable {
    var total: Int
    var blocked: Int
    var cached: Int
    var unique_domains: Int
    var percent_blocked: Double
    var blocklist_size: Int
}
struct RecentQuery: Decodable, Identifiable {
    var time: String
    var domain: String
    var qtype: String
    var blocked: Bool
    var cached: Bool
    var ms: Double
    var id: String { "\(time)-\(domain)-\(qtype)" }
}
struct QueryPageResp: Decodable {
    var rows: [RecentQuery]
    var total: Int
}
struct KnownServer: Codable, Identifiable, Hashable { var id: String; var name: String; var api: String }
struct FoundServer: Hashable { var name: String; var api: String }
struct HelperStatus: Decodable {
    var api: String; var name: String; var remote: String
    var enabled: Bool; var up: Bool; var using_fallback: Bool
    var listening: Bool; var error: String
    var mode: String; var method: String
}
struct PFRuleItem: Decodable, Hashable { var anchor: String; var rule: String }
struct PFConflict: Decodable { var conflict: Bool; var editable: Bool; var rules: [PFRuleItem]; var port: Int }
struct APIError: LocalizedError {
    var status: Int
    var message: String
    var errorDescription: String? { message.isEmpty ? "HTTP \(status)" : message }
}

enum HTTP {
    static func send(_ url: URL, method: String = "GET", body: [String: Any]? = nil, token: String? = nil,
                     headers: [String: String] = [:], timeout: TimeInterval = 4) async throws -> (Data, Int) {
        var req = URLRequest(url: url, timeoutInterval: timeout)
        req.httpMethod = method
        if let body {
            req.httpBody = try JSONSerialization.data(withJSONObject: body)
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        if let token, !token.isEmpty { req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        for (k, v) in headers { req.setValue(v, forHTTPHeaderField: k) }
        let (data, resp) = try await URLSession.shared.data(for: req)
        return (data, (resp as? HTTPURLResponse)?.statusCode ?? 0)
    }

    static func text(_ d: Data) -> String {
        String(data: d, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
    }

    static func checked(_ r: (Data, Int)) throws -> Data {
        guard (200..<300).contains(r.1) else { throw APIError(status: r.1, message: text(r.0)) }
        return r.0
    }
}

/// Talks to a Blocker server directly (discovery, enrollment, pause, rules).
struct ServerClient {
    var api: String
    var token: String?
    var clientID: String

    private func url(_ path: String) throws -> URL {
        guard let u = URL(string: api + path) else { throw APIError(status: 0, message: "Bad server address") }
        return u
    }
    private var headers: [String: String] {
        ["X-Blocker-Client": clientID, "X-Blocker-Name": ProcessInfo.processInfo.hostName]
    }

    func send(_ path: String, method: String = "GET", body: [String: Any]? = nil) async throws -> Data {
        try HTTP.checked(try await HTTP.send(try url(path), method: method, body: body, token: token, headers: headers))
    }
    func get<T: Decodable>(_ type: T.Type, _ path: String) async throws -> T {
        try JSONDecoder().decode(T.self, from: try await send(path))
    }
    func discovery() async throws -> DiscoveryInfo { try await get(DiscoveryInfo.self, "/api/discovery") }

    /// Asks the server for this Mac's own token. nil = waiting for admin approval.
    func enroll() async throws -> String? {
        let (data, code) = try await HTTP.send(try url("/api/enroll"), method: "POST",
                                               body: ["id": clientID, "name": ProcessInfo.processInfo.hostName])
        switch code {
        case 200: return (try JSONSerialization.jsonObject(with: data) as? [String: Any])?["token"] as? String
        case 202: return nil
        default: throw APIError(status: code, message: HTTP.text(data))
        }
    }
}

/// The optional root helper (blockerd -relay): only needed to set this Mac's DNS.
enum HelperClient {
    static let dir = "/Library/Application Support/BlockerD" // where the helper keeps relay.info and relay.token

    private static func existingFile(_ name: String) -> String? {
        let path = dir + "/" + name
        return FileManager.default.fileExists(atPath: path) ? path : nil
    }

    /// The helper announces where its control API listens (relay.info); the app assumes nothing.
    static func base() -> String? {
        guard let path = existingFile("relay.info"),
              let d = FileManager.default.contents(atPath: path),
              let o = try? JSONSerialization.jsonObject(with: d) as? [String: Any],
              let c = o["control"] as? String else { return nil }
        return "http://" + c
    }
    static func token() -> String? {
        guard let path = existingFile("relay.token") else { return nil }
        return (try? String(contentsOfFile: path, encoding: .utf8))?.trimmingCharacters(in: .whitespacesAndNewlines)
    }
    static func request(_ path: String, method: String = "GET", body: [String: Any]? = nil) async throws -> Data {
        guard let tok = token(), let b = base(), let url = URL(string: b + path) else {
            throw APIError(status: 0, message: "The helper has not announced itself")
        }
        return try HTTP.checked(try await HTTP.send(url, method: method, body: body, token: tok))
    }
}

enum Keychain {
    private static let service = "app.blockerd.client"
    private static let legacyService = "dev.blocker.client"
    private static let lock = NSLock()

    /// Machine-bound AES-256-GCM encrypted token store at
    /// ~/Library/Application Support/BlockerD/tokens.json (0600, dir 0700).
    /// Keyed via HKDF-SHA256 from this Mac's IOPlatformUUID + user UID so:
    ///   - Copying the file to another machine yields unreadable ciphertext.
    ///   - Ad-hoc & Developer ID app upgrades never break enrolled tokens.
    private struct EncryptedEnvelope: Codable {
        let v: Int
        let ct: String // base64(AES.GCM.SealedBox.combined)
    }

    private static var storeURL: URL? {
        guard let base = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first else {
            return nil
        }
        return base.appendingPathComponent("BlockerD", isDirectory: true)
            .appendingPathComponent("tokens.json", isDirectory: false)
    }

    private static func hardwareUUID() -> String {
        let service = IOServiceGetMatchingService(kIOMainPortDefault, IOServiceMatching("IOPlatformExpertDevice"))
        guard service != 0 else { return "" }
        defer { IOObjectRelease(service) }
        if let prop = IORegistryEntryCreateCFProperty(service, "IOPlatformUUID" as CFString, kCFAllocatorDefault, 0)?
            .takeRetainedValue() as? String {
            return prop.trimmingCharacters(in: .whitespacesAndNewlines)
        }
        return ""
    }

    private static func machineKey() -> SymmetricKey {
        let hw = hardwareUUID()
        let ikmStr = "blockerd-mac|\(hw)|uid=\(getuid())"
        let ikm = SymmetricKey(data: Data(ikmStr.utf8))
        return HKDF<SHA256>.deriveKey(
            inputKeyMaterial: ikm,
            salt: Data("app.blockerd.client.tokenstore.v1".utf8),
            info: Data("aes-256-gcm".utf8),
            outputByteCount: 32
        )
    }

    private static func readStoreLocked() -> [String: String] {
        guard let url = storeURL, let data = try? Data(contentsOf: url) else {
            return [:]
        }
        // Preferred format: machine-bound AES-256-GCM envelope.
        if let env = try? JSONDecoder().decode(EncryptedEnvelope.self, from: data),
           env.v == 1,
           let combined = Data(base64Encoded: env.ct),
           let box = try? AES.GCM.SealedBox(combined: combined),
           let plain = try? AES.GCM.open(box, using: machineKey()),
           let dict = try? JSONDecoder().decode([String: String].self, from: plain) {
            return dict
        }
        // One-time transparent upgrade from legacy plaintext tokens.json -> encrypted envelope.
        if let dict = try? JSONDecoder().decode([String: String].self, from: data) {
            writeStoreLocked(dict)
            return dict
        }
        return [:]
    }

    private static func writeStoreLocked(_ dict: [String: String]) {
        guard let url = storeURL else { return }
        let dir = url.deletingLastPathComponent()
        let fm = FileManager.default
        try? fm.createDirectory(at: dir, withIntermediateDirectories: true,
                                attributes: [.posixPermissions: 0o700])
        try? fm.setAttributes([.posixPermissions: 0o700], ofItemAtPath: dir.path)
        guard let plain = try? JSONEncoder().encode(dict),
              let sealed = try? AES.GCM.seal(plain, using: machineKey()),
              let combined = sealed.combined,
              let data = try? JSONEncoder().encode(EncryptedEnvelope(v: 1, ct: combined.base64EncodedString())) else {
            return
        }
        let tmp = dir.appendingPathComponent("tokens.json.tmp.\(UUID().uuidString)")
        do {
            try data.write(to: tmp, options: [])
            try fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: tmp.path)
            _ = try fm.replaceItemAt(url, withItemAt: tmp)
            try? fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
        } catch {
            try? fm.removeItem(at: tmp)
        }
    }

    private static func getFromLegacyKeychain(_ account: String) -> String? {
        for svc in [service, legacyService] {
            let q: [String: Any] = [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: svc,
                                    kSecAttrAccount as String: account, kSecReturnData as String: true,
                                    kSecMatchLimit as String: kSecMatchLimitOne]
            var out: AnyObject?
            if SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let d = out as? Data,
               let tok = String(data: d, encoding: .utf8), !tok.isEmpty {
                return tok
            }
        }
        return nil
    }

    static func get(_ account: String) -> String? {
        lock.lock()
        defer { lock.unlock() }
        var store = readStoreLocked()
        if let tok = store[account], !tok.isEmpty {
            return tok
        }
        // One-time transparent migration from macOS Keychain -> upgrade-safe 0600 store.
        if let tok = getFromLegacyKeychain(account) {
            store[account] = tok
            writeStoreLocked(store)
            return tok
        }
        return nil
    }

    static func set(_ account: String, _ value: String?) {
        lock.lock()
        defer { lock.unlock() }
        var store = readStoreLocked()
        if let value, !value.isEmpty {
            store[account] = value
            writeStoreLocked(store)
        } else {
            store.removeValue(forKey: account)
            writeStoreLocked(store)
            for svc in [service, legacyService] {
                let base: [String: Any] = [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: svc,
                                           kSecAttrAccount as String: account]
                SecItemDelete(base as CFDictionary)
            }
        }
    }

    /// Proactively migrates any readable legacy Keychain tokens for the given server IDs
    /// into the upgrade-safe 0600 store before replacing the app bundle.
    static func migrateAll(_ accounts: [String]) {
        for account in accounts where !account.isEmpty {
            _ = get(account)
        }
    }
}
