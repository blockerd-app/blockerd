import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, LocalDNSConfig, LocalDNSRecord } from "../api";
import { useToast } from "../components/Toast";
import Select from "../components/Select";
import Pagination, { useClientPagination } from "../components/Pagination";
import ForwardingRules from "../components/ForwardingRules";
import { GhostTableRows } from "../components/Ghost";
import { Globe, Plus, Search, Trash2, Save, Info, X } from "lucide-react";

type RecordType = "A" | "AAAA" | "CNAME";
type LocalDNSTab = "records" | "forwarding" | "lan";

const VALUE_PLACEHOLDER: Record<RecordType, string> = {
  A: "10.0.2.50",
  AAAA: "fd00::50",
  CNAME: "nas.lan",
};

export default function LocalDNS({ readOnly = false }: { readOnly?: boolean }) {
  const qc = useQueryClient();
  const toast = useToast();

  const [tab, setTab] = useState<LocalDNSTab>("records");
  const [showAddRecord, setShowAddRecord] = useState(false);

  // New record form state
  const [name, setName] = useState("");
  const [recType, setRecType] = useState<RecordType>("A");
  const [value, setValue] = useState("");
  const [ttl, setTtl] = useState("300");
  const [comment, setComment] = useState("");

  // Table search & type filter
  const [search, setSearch] = useState("");
  const [typeFilter, setTypeFilter] = useState<"ALL" | RecordType>("ALL");

  // LAN / Router forwarding config state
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
      setShowAddRecord(false);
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
      toast.success("Saved LAN & mDNS settings");
    },
    onError: (err: Error) => {
      toast.error(err.message || "Failed to save LAN DNS settings");
    },
  });

  const records = recordsQ.data ?? [];
  const enabledRules = (configQ.data?.rules ?? []).filter((r) => r.enabled).length;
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
      ...(configQ.data ?? {}),
      upstream: upstream.trim(),
      domains,
      reverse,
      single_label: singleLabel,
      mdns,
      rules: configQ.data?.rules ?? [],
    });
  };

  return (
    <section className="panel">
      {/* Unified Header + Status Pills + Segmented Sub-Tabs */}
      <div className="panel-header">
        <div className="panel-title-group">
          <div className="panel-icon-badge">
            <Globe size={18} />
          </div>
          <div>
            <h2>Local DNS</h2>
            <p className="panel-subtitle">
              Custom LAN records, split-DNS forwarding rules, and <code>*.local</code> discovery
            </p>
          </div>
        </div>

        <div className="enc-header-right">
          <div className="enc-live-pills">
            <span className={`enc-live-pill ${records.length > 0 ? "on" : ""}`}>
              <span className="status-dot" />
              {records.length} {records.length === 1 ? "Record" : "Records"}
            </span>
            <span className={`enc-live-pill ${enabledRules > 0 ? "on" : ""}`}>
              <span className="status-dot" />
              {enabledRules} {enabledRules === 1 ? "Rule" : "Rules"}
            </span>
            <span className={`enc-live-pill ${mdns ? "on" : ""}`}>
              <span className="status-dot" />
              mDNS {mdns ? "On" : "Off"}
            </span>
          </div>

          <div className="segmented-control" role="tablist" aria-label="Local DNS sections">
            <button
              type="button"
              role="tab"
              aria-selected={tab === "records"}
              className={`segment-btn ${tab === "records" ? "active" : ""}`}
              onClick={() => setTab("records")}
            >
              Records
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={tab === "forwarding"}
              className={`segment-btn ${tab === "forwarding" ? "active" : ""}`}
              onClick={() => setTab("forwarding")}
            >
              Forwarding
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={tab === "lan"}
              className={`segment-btn ${tab === "lan" ? "active" : ""}`}
              onClick={() => setTab("lan")}
            >
              LAN &amp; mDNS
            </button>
          </div>
        </div>
      </div>

      <div key={tab} className="view-fade">
        {tab === "records" && (
          <div className="ldns-section">
            {showAddRecord && !readOnly && (
              <form onSubmit={submitRecord} className="ldns-add-card">
                <div className="ldns-add-head">
                  <strong>New Local DNS Record</strong>
                  <span className="cf-muted">
                    Automatic reverse PTR records are generated for A and AAAA entries.
                  </span>
                </div>
                <div className="ldns-add-grid">
                  <div className="form-field">
                    <label htmlFor="ldns-name">Domain</label>
                    <input
                      id="ldns-name"
                      type="text"
                      className="form-input"
                      value={name}
                      onChange={(e) => setName(e.target.value)}
                      placeholder="nas.lan or *.apps.lan"
                      disabled={addRecord.isPending}
                      autoFocus
                    />
                  </div>
                  <div className="form-field">
                    <label htmlFor="ldns-type">Type</label>
                    <Select
                      id="ldns-type"
                      ariaLabel="Record type"
                      value={recType}
                      onChange={(v) => setRecType(v as RecordType)}
                      disabled={addRecord.isPending}
                      options={[
                        { value: "A", label: "A (IPv4)" },
                        { value: "AAAA", label: "AAAA (IPv6)" },
                        { value: "CNAME", label: "CNAME (Alias)" },
                      ]}
                    />
                  </div>
                  <div className="form-field">
                    <label htmlFor="ldns-val">Target</label>
                    <input
                      id="ldns-val"
                      type="text"
                      className="form-input"
                      value={value}
                      onChange={(e) => setValue(e.target.value)}
                      placeholder={VALUE_PLACEHOLDER[recType]}
                      disabled={addRecord.isPending}
                    />
                  </div>
                  <div className="form-field">
                    <label htmlFor="ldns-ttl">TTL (sec)</label>
                    <input
                      id="ldns-ttl"
                      type="number"
                      className="form-input"
                      value={ttl}
                      onChange={(e) => setTtl(e.target.value)}
                      min={1}
                      max={604800}
                      placeholder="300"
                      disabled={addRecord.isPending}
                    />
                  </div>
                  <div className="form-field ldns-note-field">
                    <label htmlFor="ldns-comment">Note (optional)</label>
                    <input
                      id="ldns-comment"
                      type="text"
                      className="form-input"
                      value={comment}
                      onChange={(e) => setComment(e.target.value)}
                      placeholder="e.g. Synology NAS"
                      maxLength={200}
                      disabled={addRecord.isPending}
                    />
                  </div>
                </div>
                <div className="cf-editor-actions">
                  <button
                    type="button"
                    className="btn btn-ghost"
                    onClick={() => setShowAddRecord(false)}
                  >
                    <X size={14} />
                    <span>Cancel</span>
                  </button>
                  <button
                    type="submit"
                    className="btn btn-primary"
                    disabled={addRecord.isPending || !name.trim() || !value.trim()}
                  >
                    <Plus size={14} />
                    <span>{addRecord.isPending ? "Adding…" : "Add record"}</span>
                  </button>
                </div>
              </form>
            )}

            <div>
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
                  <Select
                    ariaLabel="Filter by record type"
                    value={typeFilter}
                    onChange={(v) => {
                      setTypeFilter(v as "ALL" | RecordType);
                      pager.resetPage();
                    }}
                    options={[
                      { value: "ALL", label: "All Types" },
                      { value: "A", label: "A (IPv4)" },
                      { value: "AAAA", label: "AAAA (IPv6)" },
                      { value: "CNAME", label: "CNAME" },
                    ]}
                  />
                  {!readOnly && !showAddRecord && (
                    <button
                      type="button"
                      className="btn btn-primary btn-sm"
                      onClick={() => setShowAddRecord(true)}
                    >
                      <Plus size={14} />
                      <span>Add record</span>
                    </button>
                  )}
                </div>
              </div>

              <div className="table-responsive">
                <table className="modern-table fixed-table">
                  <thead>
                    <tr>
                      <th className="col-fluid">Domain</th>
                      <th className="col-fluid-md">Target</th>
                      <th className="col-fluid-sm">Note</th>
                      <th className="col-qtype">Type</th>
                      <th className="col-ttl-sm">TTL</th>
                      {!readOnly && <th className="col-actions-1 text-right">Actions</th>}
                    </tr>
                  </thead>
                  <tbody>
                    {recordsQ.isPending && !recordsQ.data ? (
                      <GhostTableRows
                        rows={5}
                        columns={[
                          { width: "74%", className: "col-fluid" },
                          { width: "62%", className: "col-fluid-md" },
                          { width: "54%", className: "col-fluid-sm" },
                          { width: 48, className: "col-qtype" },
                          { width: 52, className: "col-num" },
                          ...(!readOnly ? [{ width: 28, align: "right" as const, className: "col-actions-1" }] : []),
                        ]}
                      />
                    ) : filtered.length === 0 ? (
                      <tr>
                        <td colSpan={readOnly ? 5 : 6} className="local-dns-empty">
                          {records.length === 0
                            ? "No custom local DNS records yet. Click “Add record” to map a domain like nas.lan → 10.0.2.50."
                            : "No records match the current filter."}
                        </td>
                      </tr>
                    ) : (
                      pager.pageItems.map((rec) => (
                        <tr key={rec.id}>
                          <td className="domain cell-domain col-fluid" title={rec.name}>
                            <code>{rec.name}</code>
                          </td>
                          <td className="cell-domain col-fluid-md" title={rec.value}>
                            <code>{rec.value}</code>
                          </td>
                          <td className="local-dns-muted col-fluid-sm" title={rec.comment || ""}>
                            {rec.comment || "—"}
                          </td>
                          <td className="col-qtype">
                            <span className={`qtype-badge local-dns-type-${rec.type.toLowerCase()}`}>
                              {rec.type}
                            </span>
                          </td>
                          <td className="local-dns-muted col-ttl-sm">{rec.ttl ?? 300}s</td>
                          {!readOnly && (
                            <td className="col-actions-1 text-right">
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
          </div>
        )}

        {tab === "forwarding" && (
          <ForwardingRules config={configQ.data} readOnly={readOnly} embedded />
        )}

        {tab === "lan" && (
          <form onSubmit={submitConfig} className="ldns-section">
            <div className="ldns-switch-list">
              <div className="ldns-switch-row">
                <div>
                  <div className="local-dns-toggle-title">
                    Resolve <code>*.local</code> via mDNS
                  </div>
                  <div className="local-dns-toggle-desc">
                    Answer Bonjour / Avahi hostnames (e.g. <code>raspi-400.local</code>) on your LAN.
                  </div>
                </div>
                <button
                  type="button"
                  role="switch"
                  aria-checked={mdns}
                  aria-label="Resolve .local via mDNS"
                  disabled={readOnly}
                  className={`switch-toggle ${mdns ? "on" : ""}`}
                  onClick={() => {
                    setMdns((v) => !v);
                    setCfgDirty(true);
                  }}
                >
                  <span className="switch-thumb" />
                </button>
              </div>

              <div className="ldns-switch-row">
                <div>
                  <div className="local-dns-toggle-title">Keep single-label names local</div>
                  <div className="local-dns-toggle-desc">
                    Forward bare hostnames (e.g. <code>nas</code>) to the LAN router upstream below, or keep them from leaking to public DNS.
                  </div>
                </div>
                <button
                  type="button"
                  role="switch"
                  aria-checked={singleLabel}
                  aria-label="Keep single-label names local"
                  disabled={readOnly}
                  className={`switch-toggle ${singleLabel ? "on" : ""}`}
                  onClick={() => {
                    setSingleLabel((v) => !v);
                    setCfgDirty(true);
                  }}
                >
                  <span className="switch-thumb" />
                </button>
              </div>

              <div className="ldns-switch-row">
                <div>
                  <div className="local-dns-toggle-title">Forward private reverse PTR lookups</div>
                  <div className="local-dns-toggle-desc">
                    Send private RFC 1918 reverse lookups (<code>10.x</code>, <code>192.168.x</code>, <code>172.16–31.x</code>) to the LAN router upstream when configured.
                  </div>
                </div>
                <button
                  type="button"
                  role="switch"
                  aria-checked={reverse}
                  aria-label="Forward private reverse PTR lookups"
                  disabled={readOnly}
                  className={`switch-toggle ${reverse ? "on" : ""}`}
                  onClick={() => {
                    setReverse((v) => !v);
                    setCfgDirty(true);
                  }}
                >
                  <span className="switch-thumb" />
                </button>
              </div>
            </div>

            <div className="enc-block">
              <div className="local-dns-cf-fields">
                <div className="form-field">
                  <label htmlFor="local-dns-upstream">Default LAN Router Upstream IP (optional)</label>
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

              <div className="local-dns-info-note" style={{ marginTop: 12 }}>
                <Info size={14} />
                <span>
                  Used as a fallback when no explicit rule in the <strong>Forwarding</strong> tab matches. Only set this if your router answers LAN names locally without forwarding back to BlockerD (automatic loop protection is enabled).
                </span>
              </div>
            </div>

            {!readOnly && (
              <div className="enc-footer-bar">
                <span className="hint" style={{ fontSize: 12.5 }}>
                  Changes apply immediately and flush stale LAN cache entries.
                </span>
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
        )}
      </div>
    </section>
  );
}
