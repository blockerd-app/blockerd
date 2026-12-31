import { useEffect, useState } from "react";
import type { AppState } from "../lib/useAppState";
import { BLOCKER_THEMES, useTheme } from "../lib/useTheme";
import {
  CheckForUpdates,
  InstallLocalService,
  OpenInBrowser,
  RestoreSystemDefaults,
  ScanNetwork,
  SetCheckUpdates,
  SetDNS,
  SetDNSMethod,
  SetNetwork,
  SetProbePorts,
  StopLocalService,
  UninstallBlocker,
} from "../../bindings/app/app";
import { useToast } from "../components/Toast";
import Modal from "../components/Modal";
import Switch from "../components/Switch";
import {
  AlertTriangle,
  ArrowLeftRight,
  ArrowUpCircle,
  CheckCircle2,
  Download,
  ExternalLink,
  GitBranch,
  Info,
  Lock,
  Palette,
  Radio,
  RefreshCw,
  RotateCcw,
  Shield,
  Trash2,
} from "lucide-react";

type Dot = "allow" | "warning" | "block";

function StatusDot({ color }: { color: Dot }) {
  return <span className={`status-dot status-dot-${color}`} />;
}

export default function Settings({ state }: { state: AppState }) {
  const { theme, setTheme } = useTheme();
  const [probePorts, setProbePorts] = useState(state.probePorts);
  const [confirmStop, setConfirmStop] = useState(false);
  const [confirmRestore, setConfirmRestore] = useState(false);
  const [showUninstall, setShowUninstall] = useState(false);
  const [purgeData, setPurgeData] = useState(true);
  const [resetting, setResetting] = useState(false);
  const [uninstalling, setUninstalling] = useState(false);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const toast = useToast();

  async function handleCheckUpdates() {
    setCheckingUpdate(true);
    const err = await CheckForUpdates();
    setCheckingUpdate(false);
    if (err) {
      toast.error(err);
    } else {
      toast.success("Checked for updates");
    }
  }

  const os = (state as AppState & { os?: string }).os ?? "linux";
  const isWindows = os === "windows";
  const isLinux = os === "linux";
  const firewallLabel = isWindows ? "Windows Firewall" : isLinux ? "nftables" : "pf";
  const serviceLabel = isWindows
    ? "Windows Service"
    : isLinux
      ? "systemd service"
      : "LaunchDaemon";
  const dataPathLabel = isWindows
    ? "C:\\ProgramData\\BlockerD"
    : isLinux
      ? "/var/lib/blockerd"
      : "/Library/Application Support/BlockerD";

  const [wantPF, setWantPF] = useState(state.localNet?.pf_active ?? false);
  const [wantDNS, setWantDNS] = useState(state.localNet?.sysdns ?? false);
  const [applying, setApplying] = useState(false);

  useEffect(() => {
    if (applying) return;
    setWantPF(state.localNet?.pf_active ?? false);
    setWantDNS(state.localNet?.sysdns ?? false);
  }, [state.localNet?.pf_active, state.localNet?.sysdns, applying]);

  async function runAction(label: string, fn: () => Promise<string>) {
    const err = await fn();
    if (err) {
      toast.error(err);
      return false;
    }
    toast.success(`${label}: done`);
    return true;
  }

  const serviceRunning = state.link === "ready";
  const serviceDot: Dot = !serviceRunning
    ? "block"
    : state.localNet == null
      ? "warning"
      : "allow";
  const serviceDescription = !serviceRunning
    ? "Not running. Start it to use BlockerD on this device."
    : state.localNet == null
      ? "Running, but its network status could not be read."
      : isWindows
        ? `Running (system DNS: ${state.localNet.sysdns ? "BlockerD" : "unchanged"})`
        : `Running (${state.localNet.pf_active ? `${firewallLabel} redirect 53 → ${state.localNet.pf_port}` : `${firewallLabel} redirect off`}, system DNS: ${state.localNet.sysdns ? "BlockerD" : "unchanged"})`;

  const netChanged =
    state.localNet != null &&
    (wantPF !== state.localNet.pf_active || wantDNS !== state.localNet.sysdns);
  const canRevert =
    state.localNet != null && (state.localNet.pf_active || state.localNet.sysdns);

  async function applyNetwork() {
    setApplying(true);
    await SetNetwork(isWindows ? false : wantPF, wantDNS);
    setApplying(false);
  }

  async function revertNetwork() {
    setApplying(true);
    await SetNetwork(false, false);
    setApplying(false);
    toast.success("Network routing reverted");
  }

  const relayDot: Dot = state.helper?.enabled === true ? "allow" : "warning";
  const relayDescription = state.helper
    ? `Relay ${state.helper.enabled ? "on" : "off"} (mode: ${state.helper.mode}, listening: ${state.helper.listening ? "yes" : "no"})`
    : "Relay helper is not installed or not responding.";

  const installDnsPort = isWindows ? 53 : 5300;

  return (
    <div className="page-wrap">
      <div className="page-header">
        <div>
          <h2>Settings</h2>
          <p className="page-subtitle">
            Configure appearance, background services, ports, and system reset options.
          </p>
        </div>
      </div>

      <div className="page-scroll">
        <div className="panel">
          {/* Appearance / 4 Glass Themes */}
          <div className="card">
            <div className="card-header">
              <h3>
                <Palette size={15} className="card-title-icon" />
                Appearance
              </h3>
            </div>
            <div className="theme-grid">
              {BLOCKER_THEMES.map((t) => {
                const selected = theme === t.id;
                return (
                  <button
                    key={t.id}
                    type="button"
                    className={`theme-preview-card ${selected ? "selected" : ""}`}
                    onClick={() => setTheme(t.id)}
                  >
                    <div
                      className="theme-preview-swatch"
                      style={{
                        background: `linear-gradient(180deg, ${t.bg[0]}, ${t.bg[1]})`,
                      }}
                    >
                      <span
                        className="theme-preview-orb orb-1"
                        style={{ background: t.primary[0] }}
                      />
                      <span
                        className="theme-preview-orb orb-2"
                        style={{ background: t.secondary[1] }}
                      />
                      <Shield size={22} style={{ color: t.primary[0], position: "relative" }} />
                    </div>
                    <div className="theme-preview-footer">
                      <span>{t.name}</span>
                      {selected && (
                        <CheckCircle2 size={14} style={{ color: t.primary[0] }} />
                      )}
                    </div>
                  </button>
                );
              })}
            </div>
          </div>

          {state.isLocalServer ? (
            <>
              <div className="card">
                <div className="card-header">
                  <h3>
                    <Lock size={15} className="card-title-icon" />
                    Local BlockerD Service
                  </h3>
                  <StatusDot color={serviceDot} />
                </div>
                <p className="muted">{serviceDescription}</p>
                {serviceRunning && state.localNet == null && state.netError && (
                  <p className="error mono-sm">{state.netError}</p>
                )}
                <hr className="card-divider" />
                <div className="row row-between row-wrap">
                  <p className="muted" style={{ margin: 0, flex: 1, minWidth: 200 }}>
                    Runs in the background ({serviceLabel}) to manage DNS routing. Stopping it
                    reverts system settings first.
                  </p>
                  {serviceRunning ? (
                    <button
                      className="btn btn-danger-outline btn-sm"
                      onClick={() => setConfirmStop(true)}
                    >
                      Stop service…
                    </button>
                  ) : (
                    <button
                      className="btn btn-primary btn-sm"
                      onClick={() =>
                        runAction("Start service", () =>
                          InstallLocalService(installDnsPort, 8553),
                        )
                      }
                    >
                      Start service
                    </button>
                  )}
                </div>
              </div>

              <div className="card">
                <h3>
                  <GitBranch size={15} className="card-title-icon" />
                  Network Routing
                </h3>

                {!isWindows && (
                  <label className="switch-row">
                    <span>
                      Redirect port 53 with {firewallLabel}
                      <span className="switch-row-sub">
                        Sends DNS sent to 127.0.0.1:53 to BlockerD (port{" "}
                        {state.localNet?.pf_port ?? 5300}).
                      </span>
                    </span>
                    <input
                      type="checkbox"
                      checked={wantPF}
                      onChange={(e) => setWantPF(e.target.checked)}
                      disabled={state.localNet == null}
                    />
                  </label>
                )}

                <label className="switch-row">
                  <span>
                    Use BlockerD as system DNS
                    <span className="switch-row-sub">
                      Sets 127.0.0.1 as the DNS server on active network interfaces. Restored when
                      turned off.
                    </span>
                  </span>
                  <input
                    type="checkbox"
                    checked={wantDNS}
                    onChange={(e) => setWantDNS(e.target.checked)}
                    disabled={state.localNet == null}
                  />
                </label>

                {!isWindows && wantDNS && !wantPF && (state.localNet?.pf_port ?? 5300) !== 53 && (
                  <p className="warning-note">
                    <AlertTriangle size={13} />
                    System DNS needs the {firewallLabel} redirect when listening on an unprivileged
                    port.
                  </p>
                )}

                <hr className="card-divider" />
                <div className="row row-between row-wrap">
                  <p className="muted" style={{ margin: 0, flex: 1, minWidth: 160 }}>
                    {state.localNet == null ? "Status unavailable." : state.helperNote}
                  </p>
                  <div className="row">
                    <button
                      className="btn btn-secondary btn-sm"
                      disabled={applying || !canRevert}
                      onClick={revertNetwork}
                    >
                      Revert all
                    </button>
                    <button
                      className="btn btn-primary btn-sm"
                      disabled={!netChanged || applying || state.localNet == null}
                      onClick={applyNetwork}
                    >
                      {applying ? "Applying…" : "Apply"}
                    </button>
                  </div>
                </div>
              </div>
            </>
          ) : state.usingLocalDaemonForward ? (
            <div className="card">
              <div className="card-header">
                <h3>
                  <ArrowLeftRight size={15} className="card-title-icon" />
                  Remote DNS Forwarding (Local BlockerD)
                </h3>
                <StatusDot color={state.dnsOn ? "allow" : "warning"} />
              </div>
              <p className="muted">
                {state.dnsOn
                  ? `Forwarding this device's DNS to ${state.localNet?.remote_dns || state.currentRemoteDNSAddr} via your local BlockerD service.`
                  : `Local BlockerD is running and ready to forward DNS to ${state.currentRemoteDNSAddr || "the selected server"}.`}
              </p>
              <hr className="card-divider" />
              <div className="row row-between row-wrap">
                <p className="muted" style={{ margin: 0, flex: 1, minWidth: 200 }}>
                  {state.helperNote || "Uses your local BlockerD daemon to route DNS to the remote server."}
                </p>
                {state.dnsOn ? (
                  <button
                    className="btn btn-danger-outline btn-sm"
                    onClick={() => SetDNS(false, false)}
                  >
                    Disable forwarding &amp; restore DNS
                  </button>
                ) : (
                  <button
                    className="btn btn-primary btn-sm"
                    onClick={() => SetDNS(true, false)}
                  >
                    Enable forwarding
                  </button>
                )}
              </div>
            </div>
          ) : (
            <div className="card">
              <div className="card-header">
                <h3>
                  <ArrowLeftRight size={15} className="card-title-icon" />
                  Relay (remote server)
                </h3>
                <StatusDot color={relayDot} />
              </div>
              <p className="muted">{relayDescription}</p>
              <hr className="card-divider" />
              <div className="row row-between row-wrap">
                <p className="muted" style={{ margin: 0, flex: 1, minWidth: 200 }}>
                  {state.helper == null
                    ? state.helperNote
                    : "The relay listens on 127.0.0.1:53 and forwards to the selected server, using fallback resolvers if it is unreachable."}
                </p>
                {state.helper ? (
                  state.helper.enabled ? (
                    <button
                      className="btn btn-danger-outline btn-sm"
                      onClick={() => SetDNS(false, false)}
                    >
                      Disable relay and restore DNS
                    </button>
                  ) : (
                    <button
                      className="btn btn-primary btn-sm"
                      onClick={() => SetDNS(true, false)}
                    >
                      Enable relay
                    </button>
                  )
                ) : (
                  <button
                    className="btn btn-primary btn-sm"
                    onClick={() =>
                      runAction("Start local service", () =>
                        InstallLocalService(installDnsPort, 8553),
                      )
                    }
                  >
                    Start local BlockerD
                  </button>
                )}
              </div>
              <hr className="card-divider" />
              <div className="row row-wrap">
                <span className="switch-row-sub" style={{ marginBottom: 6 }}>
                  Routing mode
                </span>
              </div>
              <select
                value={state.dnsMethod}
                onChange={(e) => SetDNSMethod(e.target.value)}
              >
                <option value="auto">Automatic (local redirect or relay)</option>
                <option value="relay">Forwarder (127.0.0.1:53)</option>
                <option value="pf">Packet Filter ({firewallLabel} redirect)</option>
              </select>
            </div>
          )}

          {/* System Reset & Uninstall (Parity with macOS App) */}
          <div className="card">
            <div className="card-header">
              <h3>
                <RotateCcw size={15} className="card-title-icon" />
                System Reset &amp; Uninstall
              </h3>
            </div>

            <div className="reset-action-row">
              <div className="reset-action-text">
                <div className="reset-action-title">Restore System Defaults (Reversible)</div>
                <p className="muted" style={{ margin: 0 }}>
                  Reverts all root/administrator changes: stops and removes the {serviceLabel},
                  clears {firewallLabel} rules, and resets network DNS to automatic (DHCP). Keeps
                  BlockerD installed so you can re-enable it anytime via Start service.
                </p>
              </div>
              <button
                className="btn btn-warning-outline btn-sm"
                disabled={resetting || uninstalling}
                onClick={() => setConfirmRestore(true)}
              >
                {resetting ? "Restoring…" : "Restore Defaults"}
              </button>
            </div>

            <hr className="card-divider" />

            <div className="reset-action-row">
              <div className="reset-action-text">
                <div className="reset-action-title">Uninstall BlockerD Completely</div>
                <p className="muted" style={{ margin: 0 }}>
                  Reverts every system configuration above and removes installed binaries, logs,
                  and the BlockerD app. Reinstall manually later if needed.
                </p>
              </div>
              <button
                className="btn btn-danger-outline btn-sm"
                disabled={resetting || uninstalling}
                onClick={() => setShowUninstall(true)}
              >
                <Trash2 size={13} />
                <span>Uninstall…</span>
              </button>
            </div>
          </div>

          <div className="card">
            <h3>
              <Radio size={15} className="card-title-icon" />
              Local Port Discovery
            </h3>
            <p className="muted">
              Ports to check on localhost for containerized or local BlockerD servers.
            </p>
            <div className="row" style={{ marginTop: 8 }}>
              <input
                placeholder="e.g. 8553, 8082, 5300"
                value={probePorts}
                onChange={(e) => setProbePorts(e.target.value)}
                style={{ flex: 1 }}
              />
              <button
                className="btn btn-secondary btn-sm"
                onClick={() => SetProbePorts(probePorts)}
              >
                Save
              </button>
              <button className="btn btn-tonal btn-sm" onClick={() => ScanNetwork()}>
                Probe Now
              </button>
            </div>
          </div>

          <div className="card">
            <div className="row row-between">
              <h3 style={{ margin: 0 }}>
                <Info size={15} className="card-title-icon" />
                About BlockerD
              </h3>
              <span className="muted">
                Version {state.appVersion || "dev"} ({os})
              </span>
            </div>
            <p className="muted" style={{ marginTop: 8 }}>
              High-performance network-wide ad and tracker blocker with embedded DNS proxy and live
              web analytics.
            </p>
            <p className="muted mono-sm" style={{ marginTop: 4 }}>
              Client ID: {state.clientID}
              {state.localDaemonVersion ? ` · Daemon v${state.localDaemonVersion}` : ""}
            </p>
            <hr className="card-divider" />
            <div className="switch-row">
              <span>
                Check for updates automatically (daily)
                <span className="switch-row-sub">
                  Checks downloads.blockerd.app once per day for new releases. No telemetry is sent.
                </span>
              </span>
              <Switch
                checked={state.checkUpdates !== false}
                tint="allow"
                aria-label="Check for updates automatically"
                onChange={(on) => SetCheckUpdates(on)}
              />
            </div>
            <div className="row row-between row-wrap" style={{ marginTop: 10 }}>
              <div className="row" style={{ gap: 8 }}>
                {state.updateAvailable && state.latestVersion ? (
                  <span className="badge badge-allow">
                    <ArrowUpCircle size={12} style={{ verticalAlign: -2, marginRight: 4 }} />
                    v{state.latestVersion} available
                  </span>
                ) : (
                  <span className="muted" style={{ fontSize: 12 }}>
                    {state.updateError
                      ? `Last check failed: ${state.updateError}`
                      : state.updateCheckedAt
                        ? `Up to date · Checked ${new Date(state.updateCheckedAt * 1000).toLocaleString()}`
                        : "Not checked yet"}
                  </span>
                )}
              </div>
              <div className="row">
                {state.updateAvailable && state.latestVersion && (
                  <>
                    <button
                      className="btn btn-primary btn-sm"
                      onClick={() =>
                        OpenInBrowser(state.updateDownloadURL || "https://blockerd.app/#download")
                      }
                    >
                      <Download size={13} />
                      <span>Download</span>
                    </button>
                    {state.updateReleaseNotesURL && (
                      <button
                        className="btn btn-secondary btn-sm"
                        onClick={() => OpenInBrowser(state.updateReleaseNotesURL)}
                      >
                        <span>Notes</span>
                        <ExternalLink size={12} />
                      </button>
                    )}
                  </>
                )}
                <button
                  className="btn btn-secondary btn-sm"
                  disabled={checkingUpdate}
                  onClick={handleCheckUpdates}
                >
                  <RefreshCw size={13} />
                  <span>{checkingUpdate ? "Checking…" : "Check Now"}</span>
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>

      {/* Stop service confirmation */}
      <Modal
        isOpen={confirmStop}
        onClose={() => setConfirmStop(false)}
        title="Stop the local BlockerD service?"
      >
        <p className="modal-description">
          This removes DNS redirection, restores your DNS settings, and stops the {serviceLabel}.
          You can start it again at any time.
        </p>
        <div className="modal-actions">
          <button className="btn btn-secondary" onClick={() => setConfirmStop(false)}>
            Cancel
          </button>
          <button
            className="btn btn-danger"
            onClick={() => {
              setConfirmStop(false);
              runAction("Stop service", () => StopLocalService());
            }}
          >
            Revert DNS and stop
          </button>
        </div>
      </Modal>

      {/* Restore System Defaults confirmation */}
      <Modal
        isOpen={confirmRestore}
        onClose={() => setConfirmRestore(false)}
        title="Restore System Defaults?"
      >
        <p className="modal-description">
          This stops and removes BlockerD&apos;s {serviceLabel}, clears all {firewallLabel} rules,
          and resets every active network interface to automatic (DHCP) DNS. BlockerD stays
          installed so you can re-enable it anytime via Start service.
        </p>
        <div className="modal-actions">
          <button className="btn btn-secondary" onClick={() => setConfirmRestore(false)}>
            Cancel
          </button>
          <button
            className="btn btn-danger"
            disabled={resetting}
            onClick={async () => {
              setConfirmRestore(false);
              setResetting(true);
              await runAction("Restore system defaults", () => RestoreSystemDefaults());
              setResetting(false);
            }}
          >
            Restore System Defaults
          </button>
        </div>
      </Modal>

      {/* Full Uninstall confirmation */}
      <Modal
        isOpen={showUninstall}
        onClose={() => !uninstalling && setShowUninstall(false)}
        title="Uninstall BlockerD"
      >
        <p className="modal-description">
          Requires administrator privileges to revert all root-level installation changes:
        </p>
        <ul className="uninstall-checklist">
          <li>Stop and remove BlockerD&apos;s {serviceLabel}</li>
          <li>Remove all {firewallLabel} redirect/firewall rules</li>
          <li>Reset all network interfaces to automatic DNS &amp; flush DNS cache</li>
          <li>Remove installed BlockerD binaries, logs, and desktop app files</li>
        </ul>
        <label className="switch-row" style={{ paddingTop: 12 }}>
          <span>
            Also delete saved rules, categories, config &amp; database
            <span className="switch-row-sub mono-sm">{dataPathLabel}</span>
          </span>
          <input
            type="checkbox"
            checked={purgeData}
            onChange={(e) => setPurgeData(e.target.checked)}
            disabled={uninstalling}
          />
        </label>
        <div className="modal-actions">
          <button
            className="btn btn-secondary"
            disabled={uninstalling}
            onClick={() => setShowUninstall(false)}
          >
            Cancel
          </button>
          <button
            className="btn btn-danger"
            disabled={uninstalling}
            onClick={async () => {
              setUninstalling(true);
              const ok = await runAction("Uninstall BlockerD", () => UninstallBlocker(purgeData));
              if (!ok) {
                setUninstalling(false);
                setShowUninstall(false);
              }
            }}
          >
            {uninstalling ? "Uninstalling…" : "Uninstall & Quit"}
          </button>
        </div>
      </Modal>
    </div>
  );
}
