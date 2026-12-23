import {useEffect, useState} from 'react';
import type {AppState} from '../lib/useAppState';
import {
    ConnectLocal,
    DismissSetup,
    Pause,
    PauseOptions,
    SetBlocking,
    SetDNS,
} from '../../bindings/app/app';
import type {PauseOption} from '../../bindings/app/backend/models';
import {useToast} from '../components/Toast';
import Switch from '../components/Switch';
import {ShieldCheck, Globe, Server, ShieldHalf, ListChecks} from 'lucide-react';

function linkCaption(state: AppState): string {
    if (state.link !== 'ready') return state.linkText;
    const b = state.blocking;
    if (!b) return state.linkText;
    if (b.enabled) return 'On for this device';
    if (b.until > 0) {
        const t = new Date(b.until).toLocaleTimeString();
        return `Paused until ${t}`;
    }
    return 'Paused until you turn it on';
}

export default function Protection({state}: {state: AppState}) {
    const [pauses, setPauses] = useState<PauseOption[]>([]);
    const toast = useToast();

    useEffect(() => {
        PauseOptions().then((opts) => setPauses(opts ?? []));
    }, []);

    const server = state.known?.find((s) => s.id === state.selectedID);
    const headline = server ? linkCaption(state) : 'No server found yet';
    const healthy = state.link === 'ready' && state.blocking?.enabled === true;
    const dnsOn = state.isLocalServer ? state.localNet?.sysdns === true : state.helper?.enabled === true;
    const canToggleDNS = state.link === 'ready' && (state.isLocalServer ? state.localNet != null : state.helper != null);

    function dnsCaption(): string {
        if (state.isLocalServer) {
            if (state.link !== 'ready') return 'Waiting for the Blocker service…';
            const n = state.localNet;
            if (!n) return 'Blocker service is running, but network status is unavailable.';
            if (n.sysdns && n.pf_active) return `On via pf rule: system DNS → 127.0.0.1, redirected to port ${n.pf_port}`;
            if (n.sysdns && !n.pf_active) return 'System DNS is set, but the pf redirect is not loaded. Lookups may fail.';
            if (!n.sysdns && n.pf_active) return "Off: the pf redirect is loaded, but this device isn't using it";
            return 'Off: this device uses its default network DNS';
        }
        const h = state.helper;
        if (!h) return 'Requires background helper to configure system resolver.';
        if (h.error) return h.error;
        if (h.enabled) {
            const how = h.mode === 'pf' ? 'pf rule' : 'forwarder';
            return h.using_fallback ? `On (${how}), but server unreachable: using fallback DNS` : `On via ${how}: ${h.remote}`;
        }
        return 'Off: this device uses its default network DNS';
    }

    const dnsValue =
        state.isLocalServer && state.localNet?.pf_active
            ? `53 → ${state.localNet.pf_port}`
            : state.info
              ? `Port ${state.info.dns_port}`
              : dnsOn
                ? 'Active'
                : 'Standard';

    const rules = state.rules ?? [];
    const blockCount = rules.filter((r) => r.kind === 'deny').length;
    const allowCount = rules.filter((r) => r.kind === 'allow').length;

    return (
        <div className="page-wrap">
            <div className="page-header">
                <div>
                    <h2>Protection</h2>
                    <p className="page-subtitle">{headline}</p>
                </div>
            </div>
            <div className="page-scroll">
        <div className="panel">
            {state.banner && <div className="banner">{state.banner}</div>}

            {state.needsLocalSetup && (
                <div className="card">
                    <h3>Local Blocker found</h3>
                    <p className="muted">A Blocker service is running on this machine, but DNS isn't routed through it yet.</p>
                    <div className="row" style={{marginTop: 12}}>
                        <button
                            className="btn btn-primary"
                            onClick={() => {
                                ConnectLocal(true, true);
                                toast.success('Connecting to local Blocker service…');
                            }}
                        >
                            Connect
                        </button>
                        <button className="btn btn-ghost" onClick={() => DismissSetup()}>Not now</button>
                    </div>
                </div>
            )}

            {/* One combined status + pause card, mirroring the native macOS app's
                single hero surface (icon + shield status + quick-pause row). */}
            <div className={`hero ${healthy ? 'hero-on' : 'hero-off'}`}>
                <div className="hero-top">
                    <div className="hero-icon">
                        <ShieldCheck size={28} />
                    </div>
                    <div className="hero-info">
                        <div className="hero-title-row">
                            <span className="hero-title">{healthy ? 'Protected' : 'Paused'}</span>
                            <span className="hero-pill">
                                <span className="hero-pill-dot" />
                                {healthy ? 'Filtering On' : 'Paused'}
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
                        Send this device's DNS queries through Blocker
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
            </div>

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
                    <span className="kpi-subtext">{dnsOn ? 'Filtering system DNS' : 'DNS routing off'}</span>
                </div>

                <div className="kpi-card">
                    <div className="kpi-header">
                        <span className="kpi-title">Client Rules</span>
                        <div className="kpi-icon kpi-icon-neutral">
                            <ListChecks size={16} />
                        </div>
                    </div>
                    <div className="kpi-value">{rules.length}</div>
                    <span className="kpi-subtext">{blockCount} blocked · {allowCount} allowed</span>
                </div>
            </div>
        </div>
            </div>
        </div>
    );
}
