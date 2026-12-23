import Foundation
import Observation // or ObservableObject if using Combine

extension AppModel {
    enum LocalState: Equatable { case checking, notRunning, needsSetup, active }

    private func isLoopback(_ api: String) -> Bool {
        let h = URL(string: api)?.host ?? ""
        return h == "127.0.0.1" || h == "localhost"
    }

    var needsLocalSetup: Bool {
        if setupDismissed {
            return false
        }
        if let s = server, !isLoopback(s.api), link == .ready {
            return false
        } // a remote server is in use
        return localState == .needsSetup || localState == .notRunning
    }

    private func localClient() -> ServerClient? {
        guard let s = known.first(where: { isLoopback($0.api) }) else { return nil }
        return ServerClient(api: s.api, token: Keychain.get(s.id), clientID: clientID)
    }

    /// Candidate URLs for the local daemon: default port first, then configured probePorts,
    /// then any saved loopback server URL.
    func localCandidateAPIs() -> [String] {
        var urls: [String] = ["http://127.0.0.1:8553"]
        for p in probePorts.split(separator: ",").compactMap({ Int($0.trimmingCharacters(in: .whitespaces)) })
            where (1 ... 65535).contains(p)
        {
            let u = "http://127.0.0.1:\(p)"
            if !urls.contains(u) { urls.append(u) }
        }
        for s in known where isLoopback(s.api) {
            if !urls.contains(s.api) { urls.append(s.api) }
        }
        return urls
    }

    func discoverLocal() async -> (api: String, info: DiscoveryInfo)? {
        for api in localCandidateAPIs() {
            let c = ServerClient(api: api, token: nil, clientID: clientID)
            if let d = try? await c.discovery() {
                return (api, d)
            }
        }
        return nil
    }

    /// Runs at launch, when the app is reopened, and on every poll until the local service is active.
    func detectLocal() async {
        guard let found = await discoverLocal() else {
            localState = .notRunning
            localDaemonVersion = nil
            localNet = nil
            return
        }
        let api = found.api
        let d = found.info
        localDaemonVersion = d.version
        let id = d.id ?? api
        var apiChanged = false
        if let i = known.firstIndex(where: { $0.id == id }) {
            if known[i].api != api {
                known[i].api = api
                known[i].name = d.name
                apiChanged = true
                persist()
            }
        } else if let i = known.firstIndex(where: { isLoopback($0.api) }) {
            // Update stale loopback server entry to the live local daemon.
            let oldID = known[i].id
            known[i] = KnownServer(id: id, name: d.name, api: api)
            if selectedID == oldID { selectedID = id }
            apiChanged = true
            persist()
        } else {
            known.append(KnownServer(id: id, name: d.name, api: api))
            persist()
        }
        let c = ServerClient(api: api, token: Keychain.get(id), clientID: clientID)
        await refreshLocalNet(using: c)

        let was = localState
        let active = localNet?.pf_active == true
        localState = active ? .active : .needsSetup

        let localSelected = server.map { isLoopback($0.api) } ?? false
        if (apiChanged && selectedID == id) || (localSelected && link != .ready && selectedID != id) {
            select(id)
        } else if selectedID == nil || server == nil {
            select(id)
        } else if !localSelected && link == .ready && active {
            await syncHelperTarget()
        }
    }

    func connectLocal(pf: Bool) async {
        await setNetwork(pf: pf, sysdns: false, remoteDNS: "")
        await detectLocal()
        if let id = known.first(where: { isLoopback($0.api) })?.id, selectedID != id {
            select(id)
        }
        setupDismissed = !pf
    }
}
