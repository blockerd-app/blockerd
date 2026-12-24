import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, LocalDNSConfig, LocalDNSRecord } from "../api";
import { useToast } from "../components/Toast";
import Pagination, { useClientPagination } from "../components/Pagination";
import { Globe, Plus, Search, Trash2, Network, Save, Info } from "lucide-react";

type RecordType = "A" | "AAAA" | "CNAME";

const VALUE_PLACEHOLDER: Record<RecordType, string> = {
  A: "10.0.2.50",
  AAAA: "fd00::50",
  CNAME: "nas.lan",
};

export default function LocalDNS({ readOnly = false }: { readOnly?: boolean }) {
  const qc = useQueryClient();
  const toast = useToast();

  // New record form state
  const [name, setName] = useState("");
  const [recType, setRecType] = useState<RecordType>("A");
  const [value, setValue] = useState("");
  const [ttl, setTtl] = useState("300");
  const [comment, setComment] = useState("");

  // Table search & type filter
  const [search, setSearch] = useState("");
  const [typeFilter, setTypeFilter] = useState<"ALL" | RecordType>("ALL");

  // LAN / Conditional forwarding config state
  const [upstream, setUpstream] = useState("");
  const [domainsText, setDomainsText] = useState("lan, home, home.arpa, localdomain");
  const [reverse, setReverse] = useState(true);
  const [singleLabel, setSingleLabel] = useState(true);
  const [mdns, setMdns] = useState(true);
  const [cfgDirty, setCfgDirty] = useState(false);

  const recordsQ = useQuery({
    queryKey: ["local-dns-records"],
    queryFn: api.localDNSRecords,
  });

  const configQ = useQuery({
    queryKey: ["local-dns-config"],
    queryFn: api.localDNSConfig,
  });

  useEffect(() => {
    if (!configQ.data || cfgDirty) return;
    setUpstream(configQ.data.upstream ?? "");
    setDomainsText((configQ.data.domains ?? []).join(", "));
    setReverse(!!configQ.data.reverse);
    setSingleLabel(!!configQ.data.single_label);
    setMdns(!!configQ.data.mdns);
  }, [configQ.data, cfgDirty]);

  const addRecord = useMutation({
    mutationFn: (rec: Omit<LocalDNSRecord, "id">) => api.addLocalDNSRecord(rec),
    onSuccess: (created) => {
      qc.invalidateQueries({ queryKey: ["local-dns-records"] });
      qc.invalidateQueries({ queryKey: ["cache"] });
      setName("");
      setValue("");
      setComment("");
      toast.success(`Added ${created.name} (${created.type} → ${created.value})`);
    },
    onError: (err: Error) => {
      toast.error(err.message || "Failed to add local DNS record");
    },
  });

  const deleteRecord = useMutation({
    mutationFn: (rec: LocalDNSRecord) => api.deleteLocalDNSRecord(rec.id),
    onSuccess: (_, rec) => {
      qc.invalidateQueries({ queryKey: ["local-dns-records"] });
      qc.invalidateQueries({ queryKey: ["cache"] });
      toast.info(`Removed ${rec.name} (${rec.type})`);
    },
    onError: (err: Error) => {
      toast.error(err.message || "Failed to delete local DNS record");
    },
  });

  const saveConfig = useMutation({
    mutationFn: (cfg: LocalDNSConfig) => api.setLocalDNSConfig(cfg),
    onSuccess: (saved) => {
      qc.setQueryData(["local-dns-config"], saved);
      qc.invalidateQueries({ queryKey: ["cache"] });
      setCfgDirty(false);
      toast.success("Saved LAN & conditional forwarding settings");
    },
    onError: (err: Error) => {
      toast.error(err.message || "Failed to save LAN DNS settings");
    },
  });

  const records = recordsQ.data ?? [];
  const qLower = search.trim().toLowerCase();
  const filtered = records.filter((r) => {
    if (typeFilter !== "ALL" && r.type !== typeFilter) return false;
    if (!qLower) return true;
    return (
      r.name.toLowerCase().includes(qLower) ||
      r.value.toLowerCase().includes(qLower) ||
      (r.comment ?? "").toLowerCase().includes(qLower)
    );
  });

  const pager = useClientPagination(filtered, "local-dns", 10);

  const submitRecord = (e: React.FormEvent) => {
    e.preventDefault();
    if (readOnly) return;
    const trimmedName = name.trim();
    const trimmedVal = value.trim();
    if (!trimmedName || !trimmedVal) return;
    const parsedTtl = Number.parseInt(ttl.trim(), 10);
    addRecord.mutate({
      name: trimmedName,
      type: recType,
      value: trimmedVal,
      ...(Number.isFinite(parsedTtl) && parsedTtl > 0 ? { ttl: parsedTtl } : {}),
      ...(comment.trim() ? { comment: comment.trim() } : {}),
    });
  };

  const submitConfig = (e: React.FormEvent) => {
    e.preventDefault();
    if (readOnly) return;
    const domains = domainsText
      .split(/[,\s]+/)
      .map((d) => d.trim())
      .filter(Boolean);
    saveConfig.mutate({
      upstream: upstream.trim(),
      domains,
      reverse,
      single_label: singleLabel,
      mdns,
    });
  };

  return (
    <div className="local-dns-page">
      {/* Custom Local DNS Records */}
      <section className="panel">
        <div className="panel-header">
          <div className="panel-title-group">
            <div className="panel-icon-badge">
              <Globe size={18} />
            </div>
            <div>
              <h2>Local DNS Records</h2>
              <p className="panel-subtitle">
                Map custom domains (<code>nas.lan</code>, <code>*.apps.lan</code>) to local IPv4, IPv6, or CNAME targets with automatic reverse PTR lookups.
              </p>
            </div>
          </div>
        </div>

        {!readOnly && (
          <form onSubmit={submitRecord} className="local-dns-form">
            <div className="local-dns-form-grid">
              <input
                type="text"
                className="form-input"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="Domain (e.g. nas.lan or *.apps.lan)"
                aria-label="Local domain name"
                disabled={addRecord.isPending}
              />
              <select
                className="select-input"
                value={recType}
                onChange={(e) => setRecType(e.target.value as RecordType)}
                aria-label="Record type"
                disabled={addRecord.isPending}
              >
                <option value="A">A (IPv4)</option>
                <option value="AAAA">AAAA (IPv6)</option>
                <option value="CNAME">CNAME (Alias)</option>
              </select>
              <input
                type="text"
                className="form-input"
                value={value}
                onChange={(e) => setValue(e.target.value)}
                placeholder={VALUE_PLACEHOLDER[recType]}
                aria-label="Target IP or hostname"
                disabled={addRecord.isPending}
              />
              <input
                type="number"
                className="form-input local-dns-ttl"
                value={ttl}
                onChange={(e) => setTtl(e.target.value)}
                min={1}
                max={604800}
                placeholder="TTL"
                title="TTL in seconds (default 300)"
                aria-label="TTL seconds"
                disabled={addRecord.isPending}
              />
              <input
                type="text"
                className="form-input"
                value={comment}
                onChange={(e) => setComment(e.target.value)}
                placeholder="Note (optional)"
                aria-label="Optional comment"
                maxLength={200}
                disabled={addRecord.isPending}
              />
              <button
                type="submit"
                className="btn btn-primary"
                disabled={addRecord.isPending || !name.trim() || !value.trim()}
              >
                <Plus size={14} />
                <span>Add record</span>
              </button>
            </div>
          </form>
        )}

        <div style={{ marginTop: 18 }}>
          <div className="table-toolbar">
            <div className="rules-toolbar-title">
              <span>Custom Records</span>
              <span className="rules-toolbar-count">
                {filtered.length === records.length
                  ? `${records.length}`
                  : `${filtered.length} of ${records.length}`}
              </span>
            </div>
            <div className="rules-toolbar-controls">
              <div className="search-input-wrapper">
                <Search size={14} className="search-icon" />
                <input
                  type="text"
                  className="search-input"
                  value={search}
                  onChange={(e) => {
                    setSearch(e.target.value);
                    pager.resetPage();
                  }}
                  placeholder="Search domains, IPs, notes…"
                  aria-label="Search local DNS records"
                />
                {search && (
                  <button
                    type="button"
                    className="clear-search-btn"
                    onClick={() => {
                      setSearch("");
                      pager.resetPage();
                    }}
                    aria-label="Clear search"
                  >
                    ×
                  </button>
                )}
              </div>
              <select
                className="select-input"
                value={typeFilter}
                onChange={(e) => {
                  setTypeFilter(e.target.value as "ALL" | RecordType);
                  pager.resetPage();
                }}
                aria-label="Filter by record type"
              >
                <option value="ALL">All Types</option>
                <option value="A">A (IPv4)</option>
                <option value="AAAA">AAAA (IPv6)</option>
                <option value="CNAME">CNAME</option>
              </select>
            </div>
          </div>

          <div className="table-responsive">
            <table className="modern-table">
              <thead>
                <tr>
                  <th>Domain</th>
                  <th>Type</th>
                  <th>Target</th>
                  <th>TTL</th>
                  <th>Note</th>
                  {!readOnly && <th className="text-right">Actions</th>}
                </tr>
              </thead>
              <tbody>
                {recordsQ.isLoading ? (
                  <tr>
                    <td colSpan={readOnly ? 5 : 6} className="local-dns-empty">
                      Loading local DNS records…
                    </td>
                  </tr>
                ) : filtered.length === 0 ? (
                  <tr>
                    <td colSpan={readOnly ? 5 : 6} className="local-dns-empty">
                      {records.length === 0
                        ? "No custom local DNS records yet. Add a domain like nas.lan → 10.0.2.50 above."
                        : "No records match the current filter."}
                    </td>
                  </tr>
                ) : (
                  pager.pageItems.map((rec) => (
                    <tr key={rec.id}>
                      <td className="domain cell-domain">
                        <code>{rec.name}</code>
                      </td>
                      <td>
                        <span className={`qtype-badge local-dns-type-${rec.type.toLowerCase()}`}>
                          {rec.type}
                        </span>
                      </td>
                      <td className="cell-domain">
                        <code>{rec.value}</code>
                      </td>
                      <td className="local-dns-muted">{rec.ttl ?? 300}s</td>
                      <td className="local-dns-muted">{rec.comment || "—"}</td>
                      {!readOnly && (
                        <td className="text-right">
                          <button
                            type="button"
                            className="btn-icon-table ghost"
                            title="Delete record"
                            aria-label={`Delete ${rec.name}`}
                            disabled={deleteRecord.isPending}
                            onClick={() => deleteRecord.mutate(rec)}
                          >
                            <Trash2 size={14} />
                          </button>
                        </td>
                      )}
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>

          <Pagination
            page={pager.page}
            pageSize={pager.pageSize}
            total={pager.total}
            onPageChange={pager.setPage}
            onPageSizeChange={pager.setPageSize}
          />
        </div>
      </section>

      {/* LAN Discovery & Conditional Forwarding */}
      <section className="panel">
        <div className="panel-header">
          <div className="panel-title-group">
            <div className="panel-icon-badge">
              <Network size={18} />
            </div>
            <div>
              <h2>LAN Discovery &amp; Conditional Forwarding</h2>
              <p className="panel-subtitle">
                Configure <code>*.local</code> multicast DNS and optional conditional forwarding for local LAN zones.
              </p>
            </div>
          </div>
        </div>

        <form onSubmit={submitConfig} className="local-dns-config-form">
          <div className="local-dns-toggle-grid">
            <label className="local-dns-toggle-card">
              <input
                type="checkbox"
                checked={mdns}
                disabled={readOnly}
                onChange={(e) => {
                  setMdns(e.target.checked);
                  setCfgDirty(true);
                }}
              />
              <div>
                <div className="local-dns-toggle-title">
                  Resolve <code>*.local</code> via mDNS
                </div>
                <div className="local-dns-toggle-desc">
                  Answer Bonjour / Avahi hostnames (e.g. <code>raspi-400.local</code>) on your LAN.
                </div>
              </div>
            </label>

            <label className="local-dns-toggle-card">
              <input
                type="checkbox"
                checked={singleLabel}
                disabled={readOnly}
                onChange={(e) => {
                  setSingleLabel(e.target.checked);
                  setCfgDirty(true);
                }}
              />
              <div>
                <div className="local-dns-toggle-title">Keep single-label names local</div>
                <div className="local-dns-toggle-desc">
                  Forward bare hostnames (e.g. <code>nas</code>) to the LAN upstream below, or stop them from leaking to public DNS.
                </div>
              </div>
            </label>

            <label className="local-dns-toggle-card">
              <input
                type="checkbox"
                checked={reverse}
                disabled={readOnly}
                onChange={(e) => {
                  setReverse(e.target.checked);
                  setCfgDirty(true);
                }}
              />
              <div>
                <div className="local-dns-toggle-title">Forward private reverse PTR lookups</div>
                <div className="local-dns-toggle-desc">
                  Send private RFC 1918 reverse lookups (<code>10.x</code>, <code>192.168.x</code>, <code>172.16-31.x</code>) to the LAN upstream when configured.
                </div>
              </div>
            </label>
          </div>

          <div className="local-dns-cf-fields">
            <div className="form-field">
              <label htmlFor="local-dns-upstream">Conditional Forwarding Upstream IP (optional)</label>
              <input
                id="local-dns-upstream"
                type="text"
                className="form-input"
                value={upstream}
                disabled={readOnly}
                onChange={(e) => {
                  setUpstream(e.target.value);
                  setCfgDirty(true);
                }}
                placeholder="Leave blank to disable, or enter router IP (e.g. 10.0.2.1)"
              />
            </div>

            <div className="form-field">
              <label htmlFor="local-dns-domains">Local LAN Domains (comma-separated)</label>
              <input
                id="local-dns-domains"
                type="text"
                className="form-input"
                value={domainsText}
                disabled={readOnly}
                onChange={(e) => {
                  setDomainsText(e.target.value);
                  setCfgDirty(true);
                }}
                placeholder="lan, home, home.arpa, localdomain"
              />
            </div>
          </div>

          <div className="local-dns-info-note">
            <Info size={14} />
            <span>
              Only set a Conditional Forwarding upstream if that router/server answers LAN names locally without forwarding them back to BlockerD (BlockerD also automatically guards against forwarding loops).
            </span>
          </div>

          {!readOnly && (
            <div className="local-dns-actions">
              <button
                type="submit"
                className="btn btn-primary"
                disabled={saveConfig.isPending || !cfgDirty}
              >
                <Save size={14} />
                <span>{saveConfig.isPending ? "Saving…" : "Save LAN settings"}</span>
              </button>
            </div>
          )}
        </form>
      </section>
    </div>
  );
}
