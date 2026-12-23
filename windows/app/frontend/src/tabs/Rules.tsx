import {useState} from 'react';
import type {AppState} from '../lib/useAppState';
import {AddRule, RemoveRule} from '../../bindings/app/app';
import {useToast} from '../components/Toast';
import {Search, Trash2, Plus} from 'lucide-react';

export default function Rules({state}: {state: AppState}) {
    const [domain, setDomain] = useState('');
    const [kind, setKind] = useState<'deny' | 'allow'>('deny');
    const [search, setSearch] = useState('');
    const [filter, setFilter] = useState<'all' | 'deny' | 'allow'>('all');
    const toast = useToast();

    const rules = state.rules ?? [];
    const blockCount = rules.filter((r) => r.kind === 'deny').length;
    const allowCount = rules.filter((r) => r.kind === 'allow').length;
    const filtered = rules.filter((r) => {
        const matchesSearch = !search || r.domain.toLowerCase().includes(search.toLowerCase());
        const matchesFilter = filter === 'all' || r.kind === filter;
        return matchesSearch && matchesFilter;
    });

    const submit = () => {
        if (!domain.trim()) return;
        AddRule(domain.trim(), kind);
        toast.success(`${kind === 'deny' ? 'Block' : 'Allow'} rule added for ${domain.trim()}`);
        setDomain('');
    };

    return (
        <div className="page-wrap">
            <div className="page-header">
                <div>
                    <h2>Domain Rules</h2>
                    <p className="page-subtitle">Client-specific allow and block rules applied to this device.</p>
                </div>
                <div className="row">
                    <span className="badge badge-block">{blockCount} Blocked</span>
                    <span className="badge badge-allow">{allowCount} Allowed</span>
                </div>
            </div>
            <div className="page-scroll">
        <div className="panel">
            <div className="card">
                <h3>Add Rule</h3>
                <div className="row row-wrap" style={{marginTop: 10}}>
                    <input
                        style={{flex: 1, minWidth: 220}}
                        placeholder="example.com, *.domain.com, or /regex/"
                        value={domain}
                        onChange={(e) => setDomain(e.target.value)}
                        onKeyDown={(e) => e.key === 'Enter' && submit()}
                    />
                    <select value={kind} onChange={(e) => setKind(e.target.value as 'deny' | 'allow')}>
                        <option value="deny">Block</option>
                        <option value="allow">Allow</option>
                    </select>
                    <button className="btn btn-primary" onClick={submit}>
                        <Plus size={14} />
                        Add
                    </button>
                </div>
            </div>

            <div className="card">
                <div className="row row-wrap row-between" style={{marginBottom: 12}}>
                    <div className="search-input-wrapper">
                        <Search size={14} className="search-icon" />
                        <input placeholder="Search rules" value={search} onChange={(e) => setSearch(e.target.value)} />
                    </div>
                    <div className="chip-row" style={{margin: 0}}>
                        <button className={`chip ${filter === 'all' ? 'chip-active' : ''}`} onClick={() => setFilter('all')}>
                            All
                        </button>
                        <button className={`chip ${filter === 'deny' ? 'chip-active' : ''}`} onClick={() => setFilter('deny')}>
                            Block ({blockCount})
                        </button>
                        <button className={`chip ${filter === 'allow' ? 'chip-active' : ''}`} onClick={() => setFilter('allow')}>
                            Allow ({allowCount})
                        </button>
                    </div>
                </div>

                {filtered.length === 0 && <p className="muted">No rules match.</p>}

                <div className="list-rows">
                    {filtered.map((r) => (
                        <div key={r.id} className="list-row">
                            <span style={{overflow: 'hidden', textOverflow: 'ellipsis'}}>{r.domain}</span>
                            <div className="row">
                                <span className={`badge ${r.kind === 'deny' ? 'badge-block' : 'badge-allow'}`}>
                                    {r.kind === 'deny' ? 'Block' : 'Allow'}
                                </span>
                                <span className="badge">{r.global ? 'Global' : 'This device'}</span>
                                {!r.global && (
                                    <button
                                        className="btn btn-ghost btn-sm"
                                        onClick={() => {
                                            RemoveRule(r.id);
                                            toast.info(`Removed rule for ${r.domain}`);
                                        }}
                                        aria-label={`Delete rule for ${r.domain}`}
                                    >
                                        <Trash2 size={13} />
                                    </button>
                                )}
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
