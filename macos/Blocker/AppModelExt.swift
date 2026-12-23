import AppKit
import Security
import ServiceManagement

extension AppModel {
    /// Remove the pf redirect and restore system DNS, but leave the service running.
    func revertLocalNetwork() async {
        await setNetwork(pf: false, sysdns: false, remoteDNS: "")
    }

    /// Revert pf + DNS first, then unregister the daemon (launchd stops it).
    /// The daemon also restores both itself when it receives SIGTERM, so this is belt and braces.
    func stopLocalService() async {
        await setNetwork(pf: false, sysdns: false, remoteDNS: "") // best effort; may fail if the daemon is already down
        await unregisterBundledDaemons()
        let sysPlists = [
            "/Library/LaunchDaemons/app.blockerd.service.plist",
            "/Library/LaunchDaemons/com.local.dnsfilter.service.plist",
        ]
        if sysPlists.contains(where: { FileManager.default.fileExists(atPath: $0) }) {
            let stopScript = """
            #!/bin/bash
            set -u
            /bin/launchctl bootout system/app.blockerd.service >/dev/null 2>&1 || true
            /bin/launchctl bootout system/com.local.dnsfilter.service >/dev/null 2>&1 || true
            /bin/rm -f /Library/LaunchDaemons/app.blockerd.service.plist /Library/LaunchDaemons/com.local.dnsfilter.service.plist
            """
            _ = await Self.runPrivilegedScript(stopScript)
        }
        localNet = nil
    }

    /// Returns true if the running app bundle is signed with an Apple Team ID
    /// (Developer ID Application or Apple Development). Ad-hoc signed bundles
    /// have no Team ID and cannot register SMAppService daemons on macOS 13+.
    static func appHasTeamIdentifier() -> Bool {
        var code: SecCode?
        guard SecCodeCopySelf(SecCSFlags(), &code) == errSecSuccess, let selfCode = code else {
            return false
        }
        var staticCode: SecStaticCode?
        guard SecCodeCopyStaticCode(selfCode, SecCSFlags(), &staticCode) == errSecSuccess, let sCode = staticCode else {
            return false
        }
        var infoCF: CFDictionary?
        guard SecCodeCopySigningInformation(sCode, SecCSFlags(rawValue: kSecCSSigningInformation), &infoCF) == errSecSuccess,
              let info = infoCF as? [String: Any],
              let teamID = info[kSecCodeInfoTeamIdentifier as String] as? String,
              !teamID.isEmpty else {
            return false
        }
        return true
    }

    /// Installs and bootstraps /Library/LaunchDaemons/app.blockerd.service.plist
    /// using macOS's standard administrator prompt. Makes DMG / Homebrew installs completely
    /// self-bootstrapping on fresh Macs without requiring a .pkg installer or Developer ID cert.
    @MainActor
    func installDaemonPrivileged(blockerdPath: String) async {
        await unregisterBundledDaemons()
        banner = "Requesting administrator permission to start BlockerD…"
        let script = Self.rootInstallDaemonShellScript(blockerdPath: blockerdPath)
        switch await Self.runPrivilegedScript(script) {
        case .success:
            banner = "Starting BlockerD service…"
            var up = false
            for _ in 0 ..< 15 {
                if await daemonResponds() {
                    up = true
                    await detectLocal()
                    await syncHelperTarget()
                    break
                }
                try? await Task.sleep(nanoseconds: 1_000_000_000)
            }
            banner = up ? nil : "BlockerD service installed but did not respond. Check /var/log/blockerd.err"
        case .failure(let err):
            if let nsErr = err as NSError?, nsErr.code == -128 {
                banner = "Service start cancelled."
            } else {
                banner = "Could not start BlockerD service: \(err.localizedDescription)"
            }
        }
    }

    private static func rootInstallDaemonShellScript(blockerdPath: String) -> String {
        let xmlEscapedBin = blockerdPath
            .replacingOccurrences(of: "&", with: "&amp;")
            .replacingOccurrences(of: "<", with: "&lt;")
            .replacingOccurrences(of: ">", with: "&gt;")
        return """
        #!/bin/bash
        set -euo pipefail

        DATA_DIR="/Library/Application Support/BlockerD"
        LEGACY_DATA_DIR="/Library/Application Support/Blocker"
        CONFIG="$DATA_DIR/config.json"
        PLIST="/Library/LaunchDaemons/app.blockerd.service.plist"

        # 1. Stop any older/conflicting launchd jobs and wait briefly for ports to release
        for label in app.blockerd.service app.blockerd.pf com.local.dnsfilter.service com.local.dnsfilter.pf local.blocker-service local.blocker-pf; do
            /bin/launchctl bootout "system/$label" >/dev/null 2>&1 || true
        done
        /usr/bin/pkill -x blockerd-daemon >/dev/null 2>&1 || true
        /usr/bin/pkill -x blockerd >/dev/null 2>&1 || true
        /bin/sleep 0.5
        /bin/rm -f /Library/LaunchDaemons/app.blockerd.pf.plist /Library/LaunchDaemons/com.local.dnsfilter.service.plist /Library/LaunchDaemons/com.local.dnsfilter.pf.plist

        # 2. Migrate legacy /Library/Application Support/Blocker -> BlockerD if present.
        # Handle both clean rename and partial upgrade where BlockerD exists without blocker.db.
        if [ -d "$LEGACY_DATA_DIR" ]; then
            if [ ! -d "$DATA_DIR" ]; then
                /bin/mv "$LEGACY_DATA_DIR" "$DATA_DIR"
            elif [ ! -f "$DATA_DIR/blocker.db" ] && [ -f "$LEGACY_DATA_DIR/blocker.db" ]; then
                /bin/cp -pR "$LEGACY_DATA_DIR"/. "$DATA_DIR"/
                /bin/mv "$LEGACY_DATA_DIR" "${LEGACY_DATA_DIR}.migrated" 2>/dev/null || true
            fi
        fi

        # 3. Ensure data dir and default standalone config exist (preserve existing user config)
        /bin/mkdir -p "$DATA_DIR"
        /usr/sbin/chown root:wheel "$DATA_DIR"
        /bin/chmod 755 "$DATA_DIR"

        if [ ! -f "$CONFIG" ]; then
            /bin/cat >"$CONFIG" <<'CFG_EOF'
        {
          "mode": "standalone",
          "dns": "127.0.0.1:5300",
          "http": "127.0.0.1:8553",
          "data": "/Library/Application Support/BlockerD",
          "upstream": ["1.1.1.1:53", "9.9.9.9:53"],
          "sysdns": false,
          "pf": true,
          "pf-port": 5300,
          "retain-days": 30,
          "list-refresh": "24h"
        }
        CFG_EOF
        else
            /usr/bin/sed -i '' 's|/Library/Application Support/Blocker"|/Library/Application Support/BlockerD"|g' "$CONFIG" 2>/dev/null || true
        fi
        /usr/sbin/chown root:wheel "$CONFIG"
        /bin/chmod 600 "$CONFIG"

        # 4. Write root LaunchDaemon pointing directly at the bundled blockerd binary
        /bin/cat >"$PLIST" <<'PLIST_EOF'
        <?xml version="1.0" encoding="UTF-8"?>
        <!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
        <plist version="1.0">
        <dict>
            <key>Label</key>
            <string>app.blockerd.service</string>
            <key>ProgramArguments</key>
            <array>
                <string>\(xmlEscapedBin)</string>
                <string>-config</string>
                <string>/Library/Application Support/BlockerD/config.json</string>
            </array>
            <key>RunAtLoad</key>
            <true/>
            <key>KeepAlive</key>
            <true/>
            <key>EnvironmentVariables</key>
            <dict>
                <key>PATH</key>
                <string>/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin</string>
            </dict>
            <key>StandardErrorPath</key>
            <string>/var/log/blockerd.err</string>
            <key>StandardOutPath</key>
            <string>/var/log/blockerd.log</string>
        </dict>
        </plist>
        PLIST_EOF
        /usr/sbin/chown root:wheel "$PLIST"
        /bin/chmod 644 "$PLIST"

        # 5. Bootstrap and start the daemon
        /bin/launchctl bootstrap system "$PLIST"
        /bin/launchctl kickstart -k system/app.blockerd.service >/dev/null 2>&1 || true
        """
    }

    /// Reverts EVERY root-level configuration Blocker installed (LaunchDaemons, PF rules,
    /// /etc/pf.conf edits, anchor files, and macOS network DNS settings) while keeping
    /// Blocker.app installed so the user can re-enable Blocker anytime via "Start service".
    @MainActor
    func restoreSystemDefaults() async -> Bool {
        await setNetwork(pf: false, sysdns: false) // best effort
        await unregisterBundledDaemons()

        let script = Self.rootCleanupShellScript(uninstallApp: false, purgeData: false)
        switch await Self.runPrivilegedScript(script) {
        case .success:
            localNet = nil
            helper = nil
            link = .unreachable
            banner = "System defaults restored. All PF rules, /etc/pf.conf edits, DNS settings, and background services have been reverted. Click Start service to enable Blocker again."
            await detectLocal()
            return true
        case .failure(let err):
            if let nsErr = err as NSError?, nsErr.code == -128 {
                banner = "Restore cancelled."
            } else {
                banner = "Could not restore system defaults: \(err.localizedDescription)"
            }
            return false
        }
    }

    /// Fully uninstalls Blocker: reverts every root-level configuration (LaunchDaemons, PF rules,
    /// /etc/pf.conf, DNS settings), removes installed files, logs, package receipts, optional
    /// user data (/Library/Application Support/Blocker), schedules removal of /Applications/Blocker.app,
    /// and quits the app. The user can reinstall manually later via BlockerInstaller.pkg.
    @MainActor
    func uninstallBlocker(purgeData: Bool) async -> Bool {
        await setNetwork(pf: false, sysdns: false) // best effort
        await unregisterBundledDaemons()

        let script = Self.rootCleanupShellScript(uninstallApp: true, purgeData: purgeData)
        switch await Self.runPrivilegedScript(script) {
        case .success:
            if purgeData, let bundleID = Bundle.main.bundleIdentifier {
                UserDefaults.standard.removePersistentDomain(forName: bundleID)
                UserDefaults.standard.synchronize()
            }
            NSApplication.shared.terminate(nil)
            return true
        case .failure(let err):
            if let nsErr = err as NSError?, nsErr.code == -128 {
                banner = "Uninstall cancelled."
            } else {
                banner = "Could not uninstall Blocker: \(err.localizedDescription)"
            }
            return false
        }
    }

    /// Last resort quick action: resets every network service to automatic DNS and flushes
    /// Blocker's pf anchors without uninstalling.
    func emergencyRestoreDNS() {
        Task { @MainActor in
            _ = await restoreSystemDefaults()
        }
    }

    // MARK: - Private helpers

    private func unregisterBundledDaemons() async {
        for plist in ["app.blockerd.service.plist", "app.blockerd.pf.plist", "com.local.dnsfilter.service.plist", "com.local.dnsfilter.pf.plist"] {
            let svc = SMAppService.daemon(plistName: plist)
            do {
                try await svc.unregister()
            } catch {
                // Ignore if already unregistered or not found; the privileged script also bootouts it.
            }
        }
    }

    private static func rootCleanupShellScript(uninstallApp: Bool, purgeData: Bool) -> String {
        var lines: [String] = [
            "#!/bin/bash",
            "set -u",
            "",
            "# 1. Stop background daemons and any lingering blockerd processes",
            "for label in app.blockerd.service app.blockerd.pf com.local.dnsfilter.service com.local.dnsfilter.pf local.blocker-service local.blocker-pf; do",
            "    /bin/launchctl bootout \"system/$label\" >/dev/null 2>&1 || true",
            "done",
            "/usr/bin/pkill -x blockerd-daemon >/dev/null 2>&1 || true",
            "/usr/bin/pkill -x blockerd >/dev/null 2>&1 || true",
            "sleep 1",
            "/usr/bin/pkill -9 -x blockerd-daemon >/dev/null 2>&1 || true",
            "/usr/bin/pkill -9 -x blockerd >/dev/null 2>&1 || true",
            "",
            "# 2. Flush all BlockerD PF anchors and restore stock /etc/pf.conf",
            "for a in app.blockerd com.apple/app.blockerd com.local.dnsfilter com.apple/com.local.dnsfilter com.apple/blocker local.pihole; do",
            "    /sbin/pfctl -a \"$a\" -F all >/dev/null 2>&1 || true",
            "done",
            "for bak in /etc/pf.conf.blockerd.bak /etc/pf.conf.dnsfilter.bak; do",
            "    if [ -f \"$bak\" ] && ! /usr/bin/grep -qE 'app\\.blockerd|com\\.local\\.dnsfilter' \"$bak\" 2>/dev/null; then",
            "        /bin/cp \"$bak\" /etc/pf.conf",
            "        /bin/chmod 644 /etc/pf.conf",
            "        break",
            "    fi",
            "done",
            "if /usr/bin/grep -qE 'app\\.blockerd|com\\.local\\.dnsfilter' /etc/pf.conf 2>/dev/null; then",
            "    /usr/bin/sed -i '' '/app\\.blockerd/d; /com\\.local\\.dnsfilter/d' /etc/pf.conf",
            "fi",
            "/bin/rm -f /etc/pf.anchors/app.blockerd /etc/pf-blockerd-anchor.conf /etc/pf.conf.blockerd.bak /etc/pf.anchors/com.local.dnsfilter /etc/pf-dnsfilter-anchor.conf /etc/pf.conf.dnsfilter.bak",
            "/sbin/pfctl -f /etc/pf.conf >/dev/null 2>&1 || true",
            "",
            "# 3. Reset DNS on every active network service to automatic (DHCP) and flush DNS cache",
            "/usr/sbin/networksetup -listallnetworkservices 2>/dev/null | /usr/bin/tail -n +2 | /usr/bin/grep -v '^\\*' | while IFS= read -r s; do",
            "    [ -n \"$s\" ] && /usr/sbin/networksetup -setdnsservers \"$s\" Empty >/dev/null 2>&1 || true",
            "done",
            "/usr/bin/dscacheutil -flushcache >/dev/null 2>&1 || true",
            "/usr/bin/killall -HUP mDNSResponder >/dev/null 2>&1 || true",
            "",
            "# 4. Remove root LaunchDaemon plists and legacy binary",
            "/bin/rm -f /Library/LaunchDaemons/app.blockerd.service.plist /Library/LaunchDaemons/app.blockerd.pf.plist /Library/LaunchDaemons/com.local.dnsfilter.service.plist /Library/LaunchDaemons/com.local.dnsfilter.pf.plist /usr/local/bin/blocker",
        ]

        if uninstallApp {
            lines.append(contentsOf: [
                "",
                "# 5. Remove installed templates, logs, and installer package receipts",
                "/bin/rm -rf /usr/local/share/blocker /usr/local/share/blockerd",
                "/bin/rm -f /var/log/blockerd.err /var/log/blockerd.log /var/log/blockerd-pf.* /var/log/dnsfilter-service.* /var/log/dnsfilter-pf.* /var/log/blocker-postinstall.log",
            ])
            if purgeData {
                lines.append("/bin/rm -rf \"/Library/Application Support/BlockerD\" \"/Library/Application Support/Blocker\"")
            }
            lines.append(contentsOf: [
                "for id in $(/usr/sbin/pkgutil --pkgs 2>/dev/null | /usr/bin/grep -iE 'blockerd|blocker|dnsfilter' || true); do",
                "    /usr/sbin/pkgutil --forget \"$id\" >/dev/null 2>&1 || true",
                "done",
                "",
                "# 6. Remove /Applications/BlockerD.app shortly after the app exits (fds closed so osascript returns immediately)",
                "/usr/bin/nohup /bin/sh -c 'sleep 1.5; /bin/rm -rf /Applications/BlockerD.app /Applications/Blocker.app' </dev/null >/dev/null 2>&1 &",
            ])
        }

        return lines.joined(separator: "\n") + "\n"
    }

    private static func runPrivilegedScript(_ script: String) async -> Result<Void, Error> {
        let tempURL = FileManager.default.temporaryDirectory
            .appendingPathComponent("blockerd-admin-\(UUID().uuidString).sh")
        do {
            try script.write(to: tempURL, atomically: true, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: tempURL.path)
        } catch {
            return .failure(error)
        }

        return await Task.detached(priority: .userInitiated) { () -> Result<Void, Error> in
            defer { try? FileManager.default.removeItem(at: tempURL) }
            let escaped = tempURL.path
                .replacingOccurrences(of: "\\", with: "\\\\")
                .replacingOccurrences(of: "\"", with: "\\\"")
            let source = "do shell script \"/bin/bash \" & quoted form of \"\(escaped)\" with administrator privileges"
            var errDict: NSDictionary?
            _ = NSAppleScript(source: source)?.executeAndReturnError(&errDict)
            if let errDict {
                let code = (errDict[NSAppleScript.errorNumber] as? Int) ?? -1
                let msg = (errDict[NSAppleScript.errorMessage] as? String) ?? "Administrator authentication failed"
                return .failure(NSError(domain: "app.blockerd.admin", code: code, userInfo: [NSLocalizedDescriptionKey: msg]))
            }
            return .success(())
        }.value
    }
}
