import {useEffect, useState} from 'react';
import type {AppState} from '../lib/useAppState';
import {
    ConnectLocal,
    DismissSetup,
    DismissUpdate,
    FlushCache,
    InstallLocalService,
    OpenInBrowser,
    Pause,
    PauseOptions,
    SetBlocking,
    SetDNS,
    SetToken,
} from '../../bindings/app/app';
import type {PauseOption} from '../../bindings/app/backend/models';
import {useToast} from '../components/Toast';
import Switch from '../components/Switch';
import {
    Activity,
    AlertTriangle,
    ArrowUpCircle,
    Check,
    Download,
    ExternalLink,
    Globe,
    KeyRound,
    ListChecks,
    RefreshCw,
    Server,
    ShieldAlert,
    ShieldBan,
    ShieldCheck,
    ShieldHalf,
    X,
    Zap,
} from 'lucide-react';

function linkCaption(state: AppState): string {
    if (state.link !== 'ready') return state.linkText;
    if (!state.dnsOn) return 'Connected — system DNS is not routed through BlockerD';
    const b = state.blocking;
    if (!b) return state.linkText;
    if (b.enabled) return 'On for this device';
    if (b.until > 0) {
        const t = new Date(b.until).toLocaleTimeString();
        return `Paused until ${t}`;
    }
    return 'Paused until you turn it on';
}

function formatNumber(n: number): string {
    return n.toLocaleString();
}

export default function Protection({
    state,
    onGoServers,
}: {
    state: AppState;
    onGoServers?: () => void;
}) {
    const [pauses, setPauses] = useState<PauseOption[]>([]);
    const [upgrading, setUpgrading] = useState(false);
    const [startingService, setStartingService] = useState(false);
    const [tokenInput, setTokenInput] = useState('');
    const toast = useToast();

    useEffect(() => {
        PauseOptions().then((opts) => setPauses(opts ?? []));
    }, []);

    const os = state.os || 'linux';
    const isWindows = os === 'windows';
    const firewallLabel = isWindows ? 'Windows DNS' : os === 'darwin' ? 'pf' : 'nftables';
    const installDnsPort = isWindows ? 53 : 5300;

    const server = state.known?.find((s) => s.id === state.selectedID);
    const headline = server ? linkCaption(state) : 'No server found yet';
    const healthy = state.healthy === true;
    const dnsOn = state.dnsOn === true;
    const canToggleDNS = state.canToggleDNS === true;

    const heroTitle = healthy
        ? 'Protected'
        : state.link !== 'ready'
          ? 'Offline'
          : !dnsOn
            ? 'Not Routing DNS'
            : 'Paused';
    const heroPillText = healthy
        ? 'Filtering On'
        : state.link !== 'ready'
          ? 'Offline'
          : !dnsOn
            ? 'DNS Off'
            : 'Paused';

    function dnsCaption(): string {
        if (state.isLocalServer) {
            if (state.link !== 'ready') return 'Waiting for the BlockerD service…';
            const n = state.localNet;
            if (!n) return 'BlockerD service is running, but network status is unavailable.';
            if (isWindows) {
                if (n.sysdns) return 'On: system DNS → 127.0.0.1:53';
                return 'Off: this device uses its default network DNS';
            }
            if (n.sysdns && (n.pf_active || n.pf_port === 53)) {
                return n.pf_port === 53
                    ? 'On: system DNS → 127.0.0.1:53'
                    : `On via ${firewallLabel} redirect: system DNS → 127.0.0.1 (port 53 → ${n.pf_port})`;
            }
            if (n.sysdns && !n.pf_active) {
                return `System DNS is set, but the ${firewallLabel} redirect is not loaded. Lookups may fail.`;
            }
            if (!n.sysdns && n.pf_active) {
                return `Off: the ${firewallLabel} redirect is loaded, but this device isn't using it`;
            }
            return 'Off: this device uses its default network DNS';
        }
        if (state.usingLocalDaemonForward) {
            const target = state.localNet?.remote_dns || state.currentRemoteDNSAddr || 'remote server';
            if (dnsOn) {
                return `Forwarding this device's DNS via local BlockerD → ${target}`;
            }
            if (state.localNet?.remote_dns) {
                return `Local BlockerD is currently forwarding to ${state.localNet.remote_dns}`;
            }
            return `Off: toggle on to forward system DNS to ${target}`;
        }
        const h = state.helper;
        if (!h) return 'Start the local BlockerD service (Settings) to route this device’s DNS.';
        if (h.error) return h.error;
        if (h.enabled) {
            const how = h.mode === 'pf' ? `${firewallLabel} rule` : 'forwarder';
            return h.using_fallback
                ? `On (${how}), but server unreachable: using fallback DNS`
                : `On via ${how}: ${h.remote}`;
        }
        return 'Off: this device uses its default network DNS';
    }

    const dnsValue =
        !state.isLocalServer && state.usingLocalDaemonForward && dnsOn
            ? state.localNet?.remote_dns || state.currentRemoteDNSAddr || 'Forwarded'
            : state.isLocalServer && !isWindows && state.localNet?.pf_active
              ? `53 → ${state.localNet.pf_port}`
              : state.info
                ? `Port ${state.info.dns_port}`
                : dnsOn
                  ? 'Active'
                  : 'Standard';

    const rules = state.rules ?? [];
    const blockCount = rules.filter((r) => r.kind === 'deny').length;
    const allowCount = rules.filter((r) => r.kind === 'allow').length;
    const summary = state.summary;
    const recentBlocked = state.recentBlocked ?? [];

    async function handleFlush() {
        const err = await FlushCache();
        if (err) {
            toast.error(err);
        } else {
            toast.success('DNS cache flushed');
        }
    }

    async function handleStartLocalService() {
        setStartingService(true);
        const err = await InstallLocalService(installDnsPort, 8553);
        setStartingService(false);
        if (err) {
            toast.error(err);
        } else {
            toast.success('Local BlockerD service started');
        }
    }

    async function handleUpgradeService() {
        setUpgrading(true);
        const err = await InstallLocalService(installDnsPort, 8553);
        setUpgrading(false);
        if (err) {
            toast.error(err);
        } else {
            toast.success('Local BlockerD service updated');
        }
    }

    function handleSaveToken() {
        const t = tokenInput.trim();
        if (!t) return;
        SetToken(t);
        setTokenInput('');
        toast.info('Reconnecting with token…');
    }

    return (
        <div className="page-wrap">
            <div className="page-header">
                <div>
                    <h2>Protection</h2>
                    <p className="page-subtitle">{headline}</p>
                </div>
                {state.link === 'ready' && (
                    <button
                        className="btn btn-secondary btn-sm"
                        onClick={handleFlush}
                        title="Flush DNS cache on the active server"
                    >
                        {state.flushNotice ? <Check size={13} /> : <RefreshCw size={13} />}
                        <span>{state.flushNotice || 'Flush Cache'}</span>
                    </button>
                )}
            </div>
            <div className="page-scroll">
                <div className="panel">
                    {state.banner && <div className="banner">{state.banner}</div>}

                    {state.updateAvailable &&
                        state.latestVersion &&
                        state.dismissedUpdateVersion !== state.latestVersion && (
                            <div className="update-banner-card">
                                <div className="warning-banner-body">
                                    <ArrowUpCircle size={18} className="update-banner-icon" />
                                    <div>
                                        <div className="reset-action-title">
                                            BlockerD v{state.latestVersion} is available
                                        </div>
                                        <p className="muted" style={{margin: 0}}>
                                            You are running v{state.appVersion || 'dev'}. Download the latest release for{' '}
                                            {isWindows ? 'Windows' : os === 'darwin' ? 'macOS' : 'Linux'}.
                                        </p>
                                    </div>
                                </div>
                                <div className="row" style={{flexShrink: 0}}>
                                    <button
                                        className="btn btn-primary btn-sm"
                                        onClick={() =>
                                            OpenInBrowser(
                                                state.updateDownloadURL || 'https://blockerd.app/#download',
                                            )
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
                                    <button
                                        className="btn btn-ghost btn-sm"
                                        onClick={() => DismissUpdate(state.latestVersion)}
                                        title="Dismiss until next release"
                                        aria-label="Dismiss update notification"
                                    >
                                        <X size={14} />
                                    </button>
                                </div>
                            </div>
                        )}

                    {state.daemonVersionMismatch && (
                        <div className="warning-banner-card">
                            <div className="warning-banner-body">
                                <AlertTriangle size={18} className="warning-banner-icon" />
                                <div>
                                    <div className="reset-action-title">Background service update available</div>
                                    <p className="muted" style={{margin: 0}}>
                                        Running daemon v{state.localDaemonVersion} (app is v{state.appVersion}).
                                    </p>
                                </div>
                            </div>
                            <button
                                className="btn btn-primary btn-sm"
                                disabled={upgrading}
                                onClick={handleUpgradeService}
                            >
                                {upgrading ? 'Updating…' : 'Update Service'}
                            </button>
                        </div>
                    )}

                    {state.link === 'denied' && server && (
                        <div className="card">
                            <div className="card-header">
                                <h3>
                                    <KeyRound size={15} className="card-title-icon" style={{color: 'var(--warning)'}} />
                                    Access Denied — {server.name}
                                </h3>
                            </div>
                            <p className="muted" style={{marginTop: 0}}>
                                Enter an admin or client token for {server.api} to reconnect.
                            </p>
                            <div className="row row-wrap" style={{marginTop: 10}}>
                                <input
                                    type="password"
                                    placeholder="Paste token…"
                                    value={tokenInput}
                                    onChange={(e) => setTokenInput(e.target.value)}
                                    onKeyDown={(e) => e.key === 'Enter' && handleSaveToken()}
                                    style={{flex: 1, minWidth: 200}}
                                />
                                <button
                                    className="btn btn-primary btn-sm"
                                    disabled={!tokenInput.trim()}
                                    onClick={handleSaveToken}
                                >
                                    Save &amp; Reconnect
                                </button>
                            </div>
                        </div>
                    )}

                    {state.needsLocalSetup && state.localState === 'notRunning' && (
                        <div className="card">
                            <div className="card-header">
                                <h3>
                                    <AlertTriangle size={15} className="card-title-icon" style={{color: 'var(--warning)'}} />
                                    Local BlockerD is not running
                                </h3>
                            </div>
                            <p className="muted" style={{marginTop: 0}}>
                                Start the service on this device for standalone protection, or connect to a remote BlockerD server on your network.
                            </p>
                            <div className="row row-wrap" style={{marginTop: 12}}>
                                <button
                                    className="btn btn-primary btn-sm"
                                    disabled={startingService}
                                    onClick={handleStartLocalService}
                                >
                                    {startingService ? 'Starting…' : 'Start local service'}
                                </button>
                                {onGoServers && (
                                    <button className="btn btn-secondary btn-sm" onClick={onGoServers}>
                                        Add a remote server
                                    </button>
                                )}
                                <button className="btn btn-ghost btn-sm" onClick={() => DismissSetup()}>
                                    Not now
                                </button>
                            </div>
                        </div>
                    )}

                    {state.needsLocalSetup && state.localState === 'needsSetup' && (
                        <div className="card">
                            <h3>Local BlockerD found</h3>
                            <p className="muted">
                                A BlockerD service is running on this machine, but DNS isn&apos;t routed through it yet.
                            </p>
                            <div className="row" style={{marginTop: 12}}>
                                <button
                                    className="btn btn-primary"
                                    onClick={() => {
                                        ConnectLocal(!isWindows, true);
                                        toast.success('Connecting to local BlockerD service…');
                                    }}
                                >
                                    Connect
                                </button>
                                <button className="btn btn-ghost" onClick={() => DismissSetup()}>
                                    Not now
                                </button>
                            </div>
                        </div>
                    )}

                    <div className={`hero ${healthy ? 'hero-on' : 'hero-off'}`}>
                        <div className="hero-top">
                            <div className="hero-icon">
                                {healthy ? <ShieldCheck size={28} /> : <ShieldAlert size={28} />}
                            </div>
                            <div className="hero-info">
                                <div className="hero-title-row">
                                    <span className="hero-title">{heroTitle}</span>
                                    <span className="hero-pill">
                                        <span className="hero-pill-dot" />
                                        {heroPillText}
                                    </span>
                                </div>
                                <div className="hero-caption">{headline}</div>
                                {server && (
                                    <div className="hero-meta">
                                        <Globe size={11} />
                                        {server.name} · {server.api}
                                    </div>
                                )}
                            </div>
                            <Switch
                                checked={state.blocking?.enabled === true}
                                disabled={state.link !== 'ready'}
                                tint="allow"
                                aria-label="Toggle protection"
                                onChange={(on) => {
                                    SetBlocking(on, 0);
                                    toast.success(on ? 'Protection resumed' : 'Protection paused');
                                }}
                            />
                        </div>

                        <div className="hero-pause-row">
                            <span className="hero-pause-label">Quick Pause Options</span>
                            <div className="chip-row" style={{margin: 0}}>
                                {pauses.map((p) => (
                                    <button
                                        key={p.label}
                                        className="chip"
                                        disabled={state.link !== 'ready'}
                                        onClick={() => {
                                            Pause(p.seconds);
                                            toast.info(`Protection paused (${p.label})`);
                                        }}
                                    >
                                        {p.label}
                                    </button>
                                ))}
                            </div>
                        </div>
                    </div>

                    <div className="card">
                        <div className="row row-between">
                            <h3>
                                <Globe size={15} style={{verticalAlign: -2, marginRight: 6}} />
                                System DNS Routing
                            </h3>
                        </div>
                        <div className="switch-row">
                            <span>
                                Send this device&apos;s DNS queries through BlockerD
                                <span className="switch-row-sub">{dnsCaption()}</span>
                            </span>
                            <Switch
                                checked={dnsOn}
                                disabled={!canToggleDNS}
                                tint="accent"
                                aria-label="Toggle DNS routing"
                                onChange={(on) => SetDNS(on, false)}
                            />
                        </div>
                        {((state.isLocalServer && state.localState === 'notRunning') ||
                            (!state.isLocalServer && !state.usingLocalDaemonForward && !state.helper)) && (
                            <div className="warning-banner-card" style={{marginTop: 10}}>
                                <div className="warning-banner-body">
                                    <AlertTriangle size={16} className="warning-banner-icon" />
                                    <p className="muted" style={{margin: 0}}>
                                        {state.isLocalServer
                                            ? 'The local BlockerD service is not running on this device.'
                                            : 'Start the local BlockerD service to forward this device’s DNS to the selected remote server.'}
                                    </p>
                                </div>
                                <button
                                    className="btn btn-primary btn-sm"
                                    disabled={startingService}
                                    onClick={handleStartLocalService}
                                >
                                    {startingService ? 'Starting…' : 'Start local service'}
                                </button>
                            </div>
                        )}
                    </div>

                    {summary && (
                        <div className="kpi-grid">
                            <div className="kpi-card">
                                <div className="kpi-header">
                                    <span className="kpi-title">Total Queries</span>
                                    <div className="kpi-icon kpi-icon-neutral">
                                        <Activity size={16} />
                                    </div>
                                </div>
                                <div className="kpi-value">{formatNumber(summary.total)}</div>
                                <span className="kpi-subtext">
                                    {formatNumber(summary.unique_domains)} unique domains
                                </span>
                            </div>

                            <div className="kpi-card">
                                <div className="kpi-header">
                                    <span className="kpi-title">Blocked</span>
                                    <div className="kpi-icon kpi-icon-block">
                                        <ShieldBan size={16} />
                                    </div>
                                </div>
                                <div className="kpi-value">{formatNumber(summary.blocked)}</div>
                                <span className="kpi-subtext">
                                    {summary.percent_blocked.toFixed(1)}% of all queries
                                </span>
                            </div>

                            <div className="kpi-card">
                                <div className="kpi-header">
                                    <span className="kpi-title">Cache Hits</span>
                                    <div className="kpi-icon kpi-icon-allow">
                                        <Zap size={16} />
                                    </div>
                                </div>
                                <div className="kpi-value">{formatNumber(summary.cached)}</div>
                                <span className="kpi-subtext">
                                    {formatNumber(summary.blocklist_size)} blocklist domains
                                </span>
                            </div>
                        </div>
                    )}

                    <div className="kpi-grid">
                        <div className="kpi-card">
                            <div className="kpi-header">
                                <span className="kpi-title">Active Server</span>
                                <div className="kpi-icon kpi-icon-rules">
                                    <Server size={16} />
                                </div>
                            </div>
                            <div className="kpi-value">{server?.name ?? 'None'}</div>
                            <span className="kpi-subtext">{server?.api ?? 'Not connected'}</span>
                        </div>

                        <div className="kpi-card">
                            <div className="kpi-header">
                                <span className="kpi-title">DNS Resolution</span>
                                <div className="kpi-icon kpi-icon-allow">
                                    <ShieldHalf size={16} />
                                </div>
                            </div>
                            <div className="kpi-value">{dnsValue}</div>
                            <span className="kpi-subtext">
                                {dnsOn ? 'Filtering system DNS' : 'DNS routing off'}
                            </span>
                        </div>

                        <div className="kpi-card">
                            <div className="kpi-header">
                                <span className="kpi-title">Client Rules</span>
                                <div className="kpi-icon kpi-icon-neutral">
                                    <ListChecks size={16} />
                                </div>
                            </div>
                            <div className="kpi-value">{rules.length}</div>
                            <span className="kpi-subtext">
                                {blockCount} blocked · {allowCount} allowed
                            </span>
                        </div>
                    </div>

                    {recentBlocked.length > 0 && (
                        <div className="card">
                            <div className="card-header">
                                <h3>
                                    <ShieldBan size={15} className="card-title-icon" style={{color: 'var(--block)'}} />
                                    Recently Blocked
                                </h3>
                                <span className="badge badge-block">
                                    {formatNumber(state.recentBlockedTotal || recentBlocked.length)} total
                                </span>
                            </div>
                            <div className="list-rows">
                                {recentBlocked.map((q) => (
                                    <div key={`${q.time}-${q.domain}-${q.qtype}`} className="list-row">
                                        <span className="recent-domain">{q.domain}</span>
                                        <div className="row" style={{flexShrink: 0}}>
                                            <span className="badge">{q.qtype}</span>
                                            <span className="muted mono-sm">
                                                {new Date(q.time).toLocaleTimeString([], {
                                                    hour: '2-digit',
                                                    minute: '2-digit',
                                                    second: '2-digit',
                                                })}
                                            </span>
                                        </div>
                                    </div>
                                ))}
                            </div>
                        </div>
                    )}
                </div>
            </div>
        </div>
    );
}
