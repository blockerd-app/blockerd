import {useState} from 'react';
import type {AppState} from '../lib/useAppState';
import {AddManualServer, Forget, ScanNetwork, Select, UseDiscoveredServer} from '../../bindings/app/app';
import {useToast} from '../components/Toast';
import {RadioTower, Plug, Server as ServerIcon, Trash2} from 'lucide-react';

export default function Servers({state}: {state: AppState}) {
    const [host, setHost] = useState('');
    const [port, setPort] = useState('8553');
    const [token, setToken] = useState('');
    const toast = useToast();

    const discovered = state.discoveredServers ?? [];
    const known = state.known ?? [];
    const selectedServer = known.find((s) => s.id === state.selectedID);

    function connectManual() {
        AddManualServer(host, port, token).then((ok) => {
            if (ok) {
                setHost('');
                setToken('');
                toast.success('Server connected');
            } else {
                toast.error('Could not connect to that server');
            }
        });
    }

    return (
        <div className="page-wrap">
            <div className="page-header">
                <div>
                    <h2>Network &amp; Servers</h2>
                    <p className="page-subtitle">Discover local BlockerD instances or connect by IP address.</p>
                </div>
            </div>
            <div className="page-scroll">
        <div className="panel">
            <div className="card">
                <div className="card-header">
                    <h3><RadioTower size={15} style={{verticalAlign: -2, marginRight: 6}} />Discovered Network Services</h3>
                    <button className="btn btn-ghost btn-sm" onClick={() => ScanNetwork()} disabled={state.isScanning}>
                        {state.isScanning ? 'Scanning…' : 'Scan Network'}
                    </button>
                </div>
                {discovered.length === 0 && <p className="muted">No servers found yet.</p>}
                <div className="list-rows">
                    {discovered.map((f) => {
                        const isSelected = selectedServer?.api === f.api;
                        return (
                            <div key={f.api} className="list-row">
                                <span>
                                    {f.name} — <span className="muted">{f.api}</span>
                                    {isSelected && (
                                        <span className="badge badge-allow" style={{marginLeft: 8}}>
                                            Connected
                                        </span>
                                    )}
                                </span>
                                {!isSelected && (
                                    <button
                                        className="btn btn-tonal btn-sm"
                                        onClick={() => {
                                            UseDiscoveredServer(f);
                                            toast.success(`Connecting to ${f.name}…`);
                                        }}
                                    >
                                        Use This Service
                                    </button>
                                )}
                            </div>
                        );
                    })}
                </div>
            </div>

            <div className="card">
                <h3><Plug size={15} style={{verticalAlign: -2, marginRight: 6}} />Connect Manually by IP</h3>
                <div className="row row-wrap" style={{marginTop: 10}}>
                    <input
                        placeholder="Host or IP (e.g. 10.0.2.140)"
                        value={host}
                        onChange={(e) => setHost(e.target.value)}
                        onKeyDown={(e) => e.key === 'Enter' && connectManual()}
                        style={{flex: 1, minWidth: 160}}
                    />
                    <input
                        placeholder="Port"
                        value={port}
                        onChange={(e) => setPort(e.target.value)}
                        onKeyDown={(e) => e.key === 'Enter' && connectManual()}
                        style={{width: 90}}
                    />
                </div>
                <input
                    type="password"
                    placeholder="Admin or Client Token (optional)"
                    value={token}
                    onChange={(e) => setToken(e.target.value)}
                    onKeyDown={(e) => e.key === 'Enter' && connectManual()}
                    style={{width: '100%', marginTop: 8}}
                />
                <button
                    className="btn btn-primary"
                    style={{marginTop: 10}}
                    onClick={connectManual}
                >
                    Connect
                </button>
            </div>

            <div className="card">
                <h3><ServerIcon size={15} style={{verticalAlign: -2, marginRight: 6}} />Configured Servers</h3>
                {known.length === 0 && <p className="muted" style={{marginTop: 8}}>No configured servers yet.</p>}
                <div className="list-rows" style={{marginTop: 10}}>
                    {known.map((s) => (
                        <div key={s.id} className="list-row">
                            <span>
                                {s.name} — <span className="muted">{s.api}</span>
                                {s.id === state.selectedID && <span className="badge badge-allow" style={{marginLeft: 8}}>Selected</span>}
                            </span>
                            <div className="row">
                                {s.id !== state.selectedID && (
                                    <button className="btn btn-tonal btn-sm" onClick={() => Select(s.id)}>Select</button>
                                )}
                                <button
                                    className="btn btn-ghost btn-sm"
                                    onClick={() => Forget(s.id)}
                                    aria-label={`Forget ${s.name}`}
                                    title={`Remove ${s.name}`}
                                >
                                    <Trash2 size={13} />
                                </button>
                            </div>
                        </div>
                    ))}
                </div>
            </div>
        </div>
            </div>
        </div>
    );
}
