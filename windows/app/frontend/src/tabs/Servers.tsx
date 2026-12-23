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

    return (
        <div className="page-wrap">
            <div className="page-header">
                <div>
                    <h2>Network &amp; Servers</h2>
                    <p className="page-subtitle">Discover local Blocker instances or connect by IP address.</p>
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
                    {discovered.map((f) => (
                        <div key={f.api} className="list-row">
                            <span>{f.name} — <span className="muted">{f.api}</span></span>
                            <button
                                className="btn btn-tonal btn-sm"
                                onClick={() => {
                                    UseDiscoveredServer(f);
                                    toast.success(`Connecting to ${f.name}…`);
                                }}
                            >
                                Use This Service
                            </button>
                        </div>
                    ))}
                </div>
            </div>

            <div className="card">
                <h3><Plug size={15} style={{verticalAlign: -2, marginRight: 6}} />Connect Manually by IP</h3>
                <div className="row row-wrap" style={{marginTop: 10}}>
                    <input placeholder="Host or IP" value={host} onChange={(e) => setHost(e.target.value)} style={{flex: 1, minWidth: 160}} />
                    <input placeholder="Port" value={port} onChange={(e) => setPort(e.target.value)} style={{width: 90}} />
                </div>
                <input
                    placeholder="Admin Token (optional)"
                    value={token}
                    onChange={(e) => setToken(e.target.value)}
                    style={{width: '100%', marginTop: 8}}
                />
                <button
                    className="btn btn-primary"
                    style={{marginTop: 10}}
                    onClick={() =>
                        AddManualServer(host, port, token).then((ok) => {
                            if (ok) {
                                setHost('');
                                toast.success('Server connected');
                            } else {
                                toast.error('Could not connect to that server');
                            }
                        })
                    }
                >
                    Connect
                </button>
            </div>

            <div className="card">
                <h3><ServerIcon size={15} style={{verticalAlign: -2, marginRight: 6}} />Configured Servers</h3>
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
                                    disabled={known.length <= 1}
                                    onClick={() => Forget(s.id)}
                                    aria-label={`Forget ${s.name}`}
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
