import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, Category, CategoryUpdate, Client, ClientGroup, Rule } from "../api";
import { useToast } from "../components/Toast";
import { useConfirm } from "../components/ConfirmDialog";
import Modal from "../components/Modal";
import Select from "../components/Select";
import Pagination, { useClientPagination } from "../components/Pagination";
import ClientGroupsPanel from "../components/ClientGroupsPanel";
import DeviceIcon, { deviceTypeLabel } from "../components/DeviceIcon";
import { GhostTableBlock } from "../components/Ghost";
import { copyToClipboard } from "../utils/clipboard";
import {
  Laptop,
  Trash2,
  Check,
  X,
  Plus,
  Search,
  SlidersHorizontal,
  Layers,
  Shield,
  Pause,
  Play,
  Globe,
  Key,
  Wifi,
  WifiOff,
  Users,
  Radar,
  ChevronUp,
} from "lucide-react";

const CLIENTS_OVERVIEW_STORAGE_KEY = "blockerd.clients.overviewOpen";

type StatusFilter = "all" | "online" | "offline" | "paused";
type ManageTab = "overview" | "categories" | "rules" | "access";

const accessLabel = (c: Client) => (c.revoked ? "Revoked" : c.enrolled ? "Has token" : "No token");

function formatLastSeen(ts: number): string {
  if (!ts) return "Never";
  const diff = Math.max(0, Math.floor(Date.now() / 1000) - ts);
  if (diff < 60) return "Just now";
  if (diff < 3600) return `${Math.floor(diff / 60)}m ago`;
  if (diff < 86400) return `${Math.floor(diff / 3600)}h ago`;
  return `${Math.floor(diff / 86400)}d ago`;
}

function formatPauseRemaining(untilMs: number): string {
  if (!untilMs) return "until resumed";
  const secs = Math.max(0, Math.floor((untilMs - Date.now()) / 1000));
  if (secs < 60) return `${secs}s left`;
  const mins = Math.ceil(secs / 60);
  return `${mins}m left`;
}

const ruleTypeOf = (p: string) =>
  p.length > 2 && p.startsWith("/") && p.endsWith("/")
    ? "Regex"
    : p.includes("*")
      ? "Wildcard"
      : "Domain";

function ClientManageModal({
  client,
  categories,
  rules,
  memberGroups,
  readOnly,
  onClose,
  onChanged,
  onIssueToken,
}: {
  client: Client | null;
  categories: Category[];
  rules: Rule[];
  memberGroups: ClientGroup[];
  readOnly: boolean;
  onClose: () => void;
  onChanged: () => void;
  onIssueToken: (c: Client) => void;
}) {
  const toast = useToast();
  const confirmDialog = useConfirm();
  const [tab, setTab] = useState<ManageTab>("overview");
  const [catSearch, setCatSearch] = useState("");
  const [busyCatId, setBusyCatId] = useState<string | null>(null);
  const [ruleDomain, setRuleDomain] = useState("");
  const [ruleKind, setRuleKind] = useState<"deny" | "allow">("deny");
  const [nameDraft, setNameDraft] = useState(client?.name ?? "");
  const [newIP, setNewIP] = useState("");

  // Sync drafts when switching to a different client
  const [lastId, setLastId] = useState<string | null>(null);
  if (client && client.id !== lastId) {
    setLastId(client.id);
    setTab("overview");
    setNameDraft(client.name);
    setNewIP("");
    setRuleDomain("");
    setCatSearch("");
  }

  const updateCat = useMutation({
    mutationFn: ({ id, body }: { id: string; body: CategoryUpdate; label: string }) => {
      setBusyCatId(id);
      return api.setCategory(id, body);
    },
    onSuccess: (_, vars) => {
      toast.success(`Updated "${vars.label}" for ${client?.name ?? "client"}`);
      onChanged();
    },
    onError: (err: Error) => toast.error(err.message || "Failed to update category"),
    onSettled: () => setBusyCatId(null),
  });

  const addRule = useMutation({
    mutationFn: () =>
      api.addRule({
        domain: ruleDomain.trim(),
        kind: ruleKind,
        scope: "clients",
        clients: client ? [client.id] : [],
      }),
    onSuccess: () => {
      toast.success(
        `${ruleKind === "allow" ? "Allowed" : "Blocked"} ${ruleDomain.trim()} for ${client?.name}`,
      );
      setRuleDomain("");
      onChanged();
    },
    onError: (err: Error) => toast.error(err.message || "Failed to add rule"),
  });

  const removeRuleFromClient = useMutation({
    mutationFn: (r: Rule) => {
      if (!client) return Promise.resolve();
      if (!r.global && r.clients.length <= 1) {
        return api.deleteRule(r.id);
      }
      return api.patchRule(r.id, { remove: [client.id] });
    },
    onSuccess: () => {
      toast.info(`Removed rule from ${client?.name}`);
      onChanged();
    },
    onError: (err: Error) => toast.error(err.message || "Failed to remove rule"),
  });

  const setBlocking = useMutation({
    mutationFn: ({ enabled, seconds }: { enabled: boolean; seconds: number }) =>
      client
        ? api.setClientBlocking(client.id, enabled, seconds)
        : Promise.resolve({ enabled: true, until: 0 }),
    onSuccess: (_, vars) => {
      toast.info(
        vars.enabled
          ? `Resumed protection for ${client?.name}`
          : `Paused protection for ${client?.name}`,
      );
      onChanged();
    },
    onError: (err: Error) => toast.error(err.message || "Failed to update protection"),
  });

  const patchClient = useMutation({
    mutationFn: (b: Parameters<typeof api.patchClient>[1]) =>
      client ? api.patchClient(client.id, b) : Promise.resolve(),
    onSuccess: () => {
      toast.info("Client updated");
      onChanged();
    },
    onError: (err: Error) => toast.error(err.message || "Failed to update client"),
  });

  const revokeClient = useMutation({
    mutationFn: (revoked: boolean) =>
      client ? api.setRevoked(client.id, revoked) : Promise.resolve(),
    onSuccess: () => {
      toast.info("Client access updated");
      onChanged();
    },
    onError: (err: Error) => toast.error(err.message || "Failed to update access"),
  });

  const deleteClient = useMutation({
    mutationFn: () => (client ? api.deleteClient(client.id) : Promise.resolve()),
    onSuccess: () => {
      toast.info("Client removed");
      onChanged();
      onClose();
    },
    onError: (err: Error) => toast.error(err.message || "Failed to remove client"),
  });

  const probeClient = useMutation({
    mutationFn: () => (client ? api.discoverClients(client.id) : Promise.resolve(null)),
    onSuccess: (res) => {
      if (!res) return;
      if (res.updated || res.hostnames_found || res.macs_found) {
        toast.success(
          `Probed device: ${res.hostnames_found ? "hostname found" : "no hostname"}, ${
            res.vendors_found ? "vendor identified" : res.macs_found ? "MAC found" : "no ARP entry"
          }`,
        );
      } else {
        toast.info("No additional LAN hostname or ARP record found for this device");
      }
      onChanged();
    },
    onError: (err: Error) => toast.error(err.message || "Device probe failed"),
  });

  if (!client) return null;

  const clientScopedRules = rules.filter((r) => !r.global && r.clients.includes(client.id));
  const globalRules = rules.filter((r) => r.global);

  const q = catSearch.trim().toLowerCase();
  const filteredCats = q
    ? categories.filter(
        (c) =>
          c.name.toLowerCase().includes(q) ||
          c.description.toLowerCase().includes(q) ||
          c.group.toLowerCase().includes(q),
      )
    : categories;

  const toggleCategoryForClient = (cat: Category) => {
    const isGlobalOn = cat.enabled && cat.global;
    const isClientOn = cat.enabled && !cat.global && cat.clients.includes(client.id);

    if (isGlobalOn) {
      // Switching a global category off for one client isn't supported without narrowing
      // global scope; convert to client-specific (without this client) is risky if other
      // devices expect it, so let the admin handle global scope on Categories tab or convert.
      toast.info(
        `"${cat.name}" is enabled globally for all clients. Use the Categories tab to change its global scope.`,
      );
      return;
    }

    if (isClientOn) {
      const nextClients = cat.clients.filter((id) => id !== client.id);
      updateCat.mutate({
        id: cat.id,
        label: cat.name,
        body: {
          enabled: nextClients.length > 0,
          global: false,
          clients: nextClients,
        },
      });
    } else {
      const nextClients = cat.clients.includes(client.id)
        ? cat.clients
        : [...cat.clients, client.id];
      updateCat.mutate({
        id: cat.id,
        label: cat.name,
        body: {
          enabled: true,
          global: false,
          clients: nextClients,
        },
      });
    }
  };

  const clientEnabledCatCount = categories.filter(
    (c) => c.enabled && !c.global && c.clients.includes(client.id),
  ).length;

  return (
    <Modal isOpen={true} onClose={onClose} title={`Manage ${client.name}`} maxWidth="760px">
      <div className="client-manage">
        {/* Live status strip */}
        <div className="client-manage-status">
          <div className="client-manage-badges">
            <span className={`client-status-pill ${client.online ? "online" : "offline"}`}>
              <span className="status-dot" />
              {client.online ? "Connected" : "Offline"}
            </span>
            {client.paused ? (
              <span className="badge badge-warning">
                Paused ({formatPauseRemaining(client.pause_until)})
              </span>
            ) : (
              <span className="badge badge-allow">Filtering Active</span>
            )}
            <span className="hint" style={{ fontSize: 12 }}>
              Last seen: {formatLastSeen(client.last_seen)}
            </span>
          </div>
          {!readOnly && (
            <div>
              {client.paused ? (
                <button
                  type="button"
                  className="btn btn-sm btn-primary"
                  disabled={setBlocking.isPending}
                  onClick={() => setBlocking.mutate({ enabled: true, seconds: 0 })}
                >
                  <Play size={13} />
                  <span>Resume</span>
                </button>
              ) : (
                <button
                  type="button"
                  className="btn btn-sm btn-secondary"
                  disabled={setBlocking.isPending}
                  onClick={() => setBlocking.mutate({ enabled: false, seconds: 1800 })}
                >
                  <Pause size={13} />
                  <span>Pause 30m</span>
                </button>
              )}
            </div>
          )}
        </div>

        {/* Tabs */}
        <div className="client-manage-tabs" role="tablist">
          <button
            type="button"
            role="tab"
            aria-selected={tab === "overview"}
            className={`client-tab-btn ${tab === "overview" ? "active" : ""}`}
            onClick={() => setTab("overview")}
          >
            <Laptop size={14} />
            <span>Overview &amp; IPs</span>
            {client.ips.length > 0 && <span className="client-tab-count">{client.ips.length}</span>}
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={tab === "categories"}
            className={`client-tab-btn ${tab === "categories" ? "active" : ""}`}
            onClick={() => setTab("categories")}
          >
            <Layers size={14} />
            <span>Categories</span>
            {clientEnabledCatCount > 0 && (
              <span className="client-tab-count">{clientEnabledCatCount}</span>
            )}
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={tab === "rules"}
            className={`client-tab-btn ${tab === "rules" ? "active" : ""}`}
            onClick={() => setTab("rules")}
          >
            <SlidersHorizontal size={14} />
            <span>Rules</span>
            {clientScopedRules.length > 0 && (
              <span className="client-tab-count">{clientScopedRules.length}</span>
            )}
          </button>
          {!readOnly && (
            <button
              type="button"
              role="tab"
              aria-selected={tab === "access"}
              className={`client-tab-btn ${tab === "access" ? "active" : ""}`}
              onClick={() => setTab("access")}
            >
              <Shield size={14} />
              <span>Access</span>
            </button>
          )}
        </div>

        {/* Tab 1: Overview, Identity, Network IPs & Hardware Discovery */}
        {tab === "overview" && (
          <div key="overview" className="client-tab-panel view-fade">
            <div className="client-access-card">
              <div className="client-rules-heading">Device Name &amp; Network IPs</div>
              {readOnly ? (
                <div style={{ fontWeight: 600, marginBottom: 10 }}>{client.name}</div>
              ) : (
                <div className="bar" style={{ marginBottom: 12 }}>
                  <input
                    className="grow form-input"
                    value={nameDraft}
                    placeholder="Device name"
                    onChange={(e) => setNameDraft(e.target.value)}
                    onKeyDown={(e) => {
                      if (
                        e.key === "Enter" &&
                        nameDraft.trim() &&
                        nameDraft.trim() !== client.name &&
                        !patchClient.isPending
                      ) {
                        patchClient.mutate({ name: nameDraft.trim() });
                      }
                    }}
                  />
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    disabled={
                      !nameDraft.trim() || nameDraft.trim() === client.name || patchClient.isPending
                    }
                    onClick={() => patchClient.mutate({ name: nameDraft.trim() })}
                  >
                    Save Name
                  </button>
                </div>
              )}

              <div className="scope" style={{ marginBottom: readOnly ? 0 : 10 }}>
                {client.ips.length === 0 ? (
                  <span className="hint" style={{ fontSize: 12.5 }}>
                    No IP addresses assigned yet
                  </span>
                ) : (
                  client.ips.map((a) => (
                    <span className="chip" key={a}>
                      {a}
                      {!readOnly && (
                        <button
                          type="button"
                          aria-label={`Remove ${a}`}
                          onClick={() => patchClient.mutate({ remove_ips: [a] })}
                        >
                          ×
                        </button>
                      )}
                    </span>
                  ))
                )}
              </div>

              {!readOnly && (
                <div className="bar">
                  <input
                    className="grow form-input"
                    placeholder="Add IP address (e.g. 10.0.2.105)"
                    value={newIP}
                    onChange={(e) => setNewIP(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter" && newIP.trim()) {
                        patchClient.mutate({ add_ips: [newIP.trim()] });
                        setNewIP("");
                      }
                    }}
                  />
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    disabled={!newIP.trim() || patchClient.isPending}
                    onClick={() => {
                      if (!newIP.trim()) return;
                      patchClient.mutate({ add_ips: [newIP.trim()] });
                      setNewIP("");
                    }}
                  >
                    <Plus size={13} />
                    <span>Add IP</span>
                  </button>
                </div>
              )}

              {memberGroups.length > 0 && (
                <div className="client-overview-groups">
                  <span className="client-discovery-k">Groups</span>
                  <div className="grp-chips">
                    {memberGroups.map((g) => (
                      <span key={g.id} className="grp-badge-pill">
                        <span className={`grp-dot grp-color-${g.color || "periwinkle"}`} />
                        <span>{g.name}</span>
                      </span>
                    ))}
                  </div>
                </div>
              )}
            </div>

            <div className="client-access-card">
              <div
                style={{
                  display: "flex",
                  alignItems: "center",
                  justifyContent: "space-between",
                  gap: 8,
                }}
              >
                <div className="client-rules-heading" style={{ margin: 0 }}>
                  Discovered Hardware &amp; LAN Info
                </div>
                {!readOnly && (
                  <button
                    type="button"
                    className="btn btn-sm btn-ghost"
                    disabled={probeClient.isPending || client.ips.length === 0}
                    onClick={() => probeClient.mutate()}
                  >
                    <Radar size={13} className={probeClient.isPending ? "spin" : ""} />
                    <span>{probeClient.isPending ? "Probing…" : "Re-probe"}</span>
                  </button>
                )}
              </div>
              <div className="client-discovery-grid">
                <div className="client-discovery-kv">
                  <span className="client-discovery-k">Hostname</span>
                  <span className="client-discovery-v" title={client.hostname || "Not discovered"}>
                    {client.hostname ? <code>{client.hostname}</code> : "—"}
                  </span>
                </div>
                <div className="client-discovery-kv">
                  <span className="client-discovery-k">MAC Address</span>
                  <span className="client-discovery-v" title={client.mac || "Not in ARP table"}>
                    {client.mac ? <code>{client.mac}</code> : "—"}
                  </span>
                </div>
                <div className="client-discovery-kv">
                  <span className="client-discovery-k">Hardware Vendor</span>
                  <span className="client-discovery-v">{client.vendor || "—"}</span>
                </div>
                <div className="client-discovery-kv">
                  <span className="client-discovery-k">Device Type</span>
                  <span className="client-discovery-v">
                    {client.device_type ? deviceTypeLabel(client.device_type) : "—"}
                  </span>
                </div>
              </div>
            </div>
          </div>
        )}

        {/* Tab 1: Per-Client Categories */}
        {tab === "categories" && (
          <div key="categories" className="client-tab-panel view-fade">
            <p className="hint" style={{ margin: "0 0 10px", fontSize: 12.5 }}>
              Toggle content categories specifically for <strong>{client.name}</strong> (works even
              while the device is offline — applies automatically as soon as it queries DNS).
            </p>
            <div className="category-search-wrap" style={{ marginBottom: 12 }}>
              <Search size={14} className="category-search-icon" />
              <input
                type="text"
                className="form-input category-search-input"
                placeholder="Filter categories…"
                value={catSearch}
                onChange={(e) => setCatSearch(e.target.value)}
              />
              {catSearch && (
                <button
                  type="button"
                  className="clear-search-btn"
                  aria-label="Clear filter"
                  onClick={() => setCatSearch("")}
                >
                  ×
                </button>
              )}
            </div>

            <div className="client-cat-list">
              {filteredCats.map((cat) => {
                const isGlobalOn = cat.enabled && cat.global;
                const isClientOn = cat.enabled && !cat.global && cat.clients.includes(client.id);
                const isActive = isGlobalOn || isClientOn;
                const isBusy = busyCatId === cat.id;
                return (
                  <div key={cat.id} className={`client-cat-row ${isActive ? "active" : ""}`}>
                    <div className="client-cat-info">
                      <div className="client-cat-title-row">
                        <span className="client-cat-name">{cat.name}</span>
                        {isGlobalOn ? (
                          <span className="badge badge-neutral" title="Applied to all clients">
                            <Globe size={11} style={{ marginRight: 4 }} />
                            Global
                          </span>
                        ) : isClientOn ? (
                          <span className="badge badge-allow">This client</span>
                        ) : null}
                      </div>
                      <span className="client-cat-desc">{cat.description}</span>
                    </div>
                    <button
                      type="button"
                      role="switch"
                      aria-checked={isActive}
                      aria-label={`Toggle ${cat.name} for ${client.name}`}
                      disabled={readOnly || isBusy || isGlobalOn}
                      title={
                        isGlobalOn
                          ? "Active globally for all clients (change global scope in Categories tab)"
                          : isClientOn
                            ? `Disable ${cat.name} for ${client.name}`
                            : `Enable ${cat.name} for ${client.name} only`
                      }
                      className={`switch-toggle ${isActive ? "on" : ""}`}
                      onClick={() => toggleCategoryForClient(cat)}
                    >
                      <span className="switch-thumb" />
                    </button>
                  </div>
                );
              })}
            </div>
          </div>
        )}

        {/* Tab 2: Per-Client Rules */}
        {tab === "rules" && (
          <div key="rules" className="client-tab-panel view-fade">
            <p className="hint" style={{ margin: "0 0 10px", fontSize: 12.5 }}>
              Add allow or deny rules scoped directly to <strong>{client.name}</strong>. An allow
              rule overrides all blocklists and categories for this client.
            </p>
            {!readOnly && (
              <div className="bar" style={{ marginBottom: 14 }}>
                <input
                  className="grow form-input"
                  placeholder="example.com, *.tiktok.com or /regex/"
                  value={ruleDomain}
                  onChange={(e) => setRuleDomain(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && ruleDomain.trim()) {
                      addRule.mutate();
                    }
                  }}
                />
                <Select
                  ariaLabel="Rule action"
                  value={ruleKind}
                  onChange={(v) => setRuleKind(v as "deny" | "allow")}
                  options={[
                    { value: "deny", label: "Deny (Block)" },
                    { value: "allow", label: "Allow (Whitelist)" },
                  ]}
                />
                <button
                  type="button"
                  className="btn btn-primary"
                  disabled={!ruleDomain.trim() || addRule.isPending}
                  onClick={() => addRule.mutate()}
                >
                  <Plus size={14} />
                  <span>Add</span>
                </button>
              </div>
            )}

            <div className="client-rules-section">
              <div className="client-rules-heading">
                Client-specific rules ({clientScopedRules.length})
              </div>
              {clientScopedRules.length === 0 ? (
                <p className="empty" style={{ padding: "14px 0", margin: 0 }}>
                  No custom rules assigned specifically to {client.name} yet.
                </p>
              ) : (
                <div className="client-rules-list">
                  {clientScopedRules.map((r) => (
                    <div key={r.id} className="client-rule-row">
                      <code className="client-rule-domain">{r.domain}</code>
                      <span className="qtype-badge">{ruleTypeOf(r.domain)}</span>
                      <span
                        className={`badge ${r.kind === "allow" ? "badge-allow" : "badge-block"}`}
                      >
                        {r.kind === "allow" ? "Allow" : "Deny"}
                      </span>
                      {r.clients.length > 1 && (
                        <span className="hint" style={{ fontSize: 11 }}>
                          +{r.clients.length - 1} other
                        </span>
                      )}
                      {!readOnly && (
                        <button
                          type="button"
                          className="btn-icon-table ghost"
                          style={{ marginLeft: "auto" }}
                          title={
                            r.clients.length > 1
                              ? `Remove ${client.name} from this rule`
                              : "Delete rule"
                          }
                          onClick={() => removeRuleFromClient.mutate(r)}
                        >
                          <Trash2 size={14} />
                        </button>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>

            {globalRules.length > 0 && (
              <div className="client-rules-section" style={{ marginTop: 14 }}>
                <div className="client-rules-heading">
                  Inherited global rules ({globalRules.length})
                </div>
                <div className="client-rules-list inherited">
                  {globalRules.slice(0, 12).map((r) => (
                    <div key={r.id} className="client-rule-row">
                      <code className="client-rule-domain">{r.domain}</code>
                      <span
                        className={`badge ${r.kind === "allow" ? "badge-allow" : "badge-block"}`}
                      >
                        {r.kind === "allow" ? "Allow" : "Deny"}
                      </span>
                      <span className="badge badge-neutral" style={{ marginLeft: "auto" }}>
                        Global
                      </span>
                    </div>
                  ))}
                  {globalRules.length > 12 && (
                    <div className="hint" style={{ fontSize: 12, padding: "6px 4px" }}>
                      +{globalRules.length - 12} more global rules (manage in Rules tab)
                    </div>
                  )}
                </div>
              </div>
            )}
          </div>
        )}

        {/* Tab 4: Access & Controls */}
        {tab === "access" && (
          <div key="access" className="client-tab-panel view-fade">
            <div className="client-access-card">
              <div className="client-rules-heading">Pause / Resume DNS Filtering</div>
              <p className="client-access-desc">
                Temporarily bypass ad, tracker, and category blocking for{" "}
                <strong>{client.name}</strong> only.
              </p>
              <div className="client-pause-bar">
                {client.paused ? (
                  <button
                    type="button"
                    className="btn btn-primary btn-sm"
                    disabled={setBlocking.isPending}
                    onClick={() => setBlocking.mutate({ enabled: true, seconds: 0 })}
                  >
                    <Play size={13} />
                    <span>Resume Protection Now</span>
                  </button>
                ) : (
                  <>
                    {[
                      { label: "5m", secs: 300 },
                      { label: "30m", secs: 1800 },
                      { label: "1h", secs: 3600 },
                      { label: "Until Resume", secs: 0 },
                    ].map((opt) => (
                      <button
                        key={opt.label}
                        type="button"
                        className="btn btn-secondary btn-sm"
                        disabled={setBlocking.isPending}
                        onClick={() => setBlocking.mutate({ enabled: false, seconds: opt.secs })}
                      >
                        <Pause size={12} />
                        <span>{opt.label}</span>
                      </button>
                    ))}
                  </>
                )}
              </div>
            </div>

            <div className="client-access-card">
              <div className="client-rules-heading">Client Token &amp; API Access</div>
              <p className="client-access-desc">
                Allows the BlockerD desktop app on this device to view its own logs and toggle its
                own rules.
              </p>
              <div style={{ display: "flex", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
                <span
                  className={`badge ${client.revoked ? "badge-block" : client.enrolled ? "badge-allow" : "badge-neutral"}`}
                >
                  {accessLabel(client)}
                </span>
                <button
                  type="button"
                  className="btn btn-sm btn-secondary"
                  onClick={() => onIssueToken(client)}
                >
                  <Key size={13} />
                  <span>Issue New Token</span>
                </button>
                {client.revoked ? (
                  <button
                    type="button"
                    className="btn btn-sm btn-primary"
                    onClick={() => revokeClient.mutate(false)}
                  >
                    Allow Access
                  </button>
                ) : (
                  client.enrolled && (
                    <button
                      type="button"
                      className="btn btn-sm btn-danger-outline"
                      onClick={async () => {
                        const ok = await confirmDialog({
                          title: `Revoke ${client.name}'s Access?`,
                          message: `${client.name} will immediately lose access to manage its rules and connect with its current token.`,
                          confirmLabel: "Revoke Access",
                          tone: "danger",
                        });
                        if (ok) revokeClient.mutate(true);
                      }}
                    >
                      Revoke Access
                    </button>
                  )
                )}
              </div>
            </div>

            <div className="client-access-card danger">
              <div className="client-danger-row">
                <div>
                  <div className="client-rules-heading" style={{ marginBottom: 2 }}>
                    Remove Device
                  </div>
                  <p className="client-access-desc" style={{ margin: 0 }}>
                    Deletes this client profile, IP bindings, and device-specific rules.
                  </p>
                </div>
                <button
                  type="button"
                  className="btn btn-sm btn-danger-outline"
                  onClick={async () => {
                    const ok = await confirmDialog({
                      title: `Remove ${client.name}?`,
                      message: `This deletes ${client.name}'s profile, IP bindings, and device-specific rules.`,
                      confirmLabel: "Remove Client",
                      tone: "danger",
                    });
                    if (ok) deleteClient.mutate();
                  }}
                >
                  <Trash2 size={13} />
                  <span>Remove Client</span>
                </button>
              </div>
            </div>
          </div>
        )}
      </div>
    </Modal>
  );
}

function Row({
  c,
  categoryCount,
  ruleCount,
  memberGroups,
  readOnly,
  del,
  togglePause,
  onManage,
}: {
  c: Client;
  categoryCount: number;
  ruleCount: number;
  memberGroups: ClientGroup[];
  readOnly: boolean;
  del: () => void;
  togglePause: () => void;
  onManage: () => void;
}) {
  const confirmDialog = useConfirm();
  const primaryIP = c.ips[0] ?? "";
  const extraIPCount = Math.max(0, c.ips.length - 1);
  const knownVendor = c.vendor && c.vendor !== "Private MAC" ? c.vendor : "";
  const showIPSub = primaryIP && primaryIP !== c.name;
  const hasPolicy = memberGroups.length > 0 || categoryCount > 0 || ruleCount > 0;
  const statusState = c.paused ? "paused" : c.online ? "online" : "offline";
  const statusTitle = c.paused
    ? `Paused (${formatPauseRemaining(c.pause_until)})`
    : c.online
      ? "Online"
      : "Offline";

  return (
    <tr className="client-row-clickable" onClick={onManage}>
      <td className="col-fluid">
        <div className="client-name-cell">
          <span
            className={`client-device-icon ${c.vendor || c.device_type ? "identified" : ""}`}
            title={[statusTitle, knownVendor, deviceTypeLabel(c.device_type)]
              .filter(Boolean)
              .join(" · ")}
          >
            <DeviceIcon type={c.device_type} size={15} />
            <span className={`client-icon-dot ${statusState}`} aria-label={statusTitle} />
          </span>
          <div className="client-name-stack">
            <div className="client-primary-line">
              <span className="client-display-name">{c.name}</span>
              {c.paused && (
                <span
                  className="badge badge-warning"
                  title={`Paused ${formatPauseRemaining(c.pause_until)}`}
                >
                  Paused
                </span>
              )}
            </div>
            <div className="client-sub-line">
              {showIPSub ? (
                <code className="client-sub-ip" title={c.ips.join(", ")}>
                  {primaryIP}
                </code>
              ) : (
                <span>{c.online ? "Online" : "Offline"}</span>
              )}
              {extraIPCount > 0 && (
                <span className="client-extra-ips" title={c.ips.join(", ")}>
                  +{extraIPCount} IP{extraIPCount > 1 ? "s" : ""}
                </span>
              )}
              {knownVendor && (
                <>
                  <span className="sep">·</span>
                  <span>{knownVendor}</span>
                </>
              )}
            </div>
          </div>
        </div>
      </td>
      <td>
        {hasPolicy ? (
          <div className="client-policy-pills">
            {memberGroups.map((g) => (
              <span key={g.id} className="grp-badge-pill">
                <span className={`grp-dot grp-color-${g.color || "periwinkle"}`} />
                <span>{g.name}</span>
              </span>
            ))}
            {categoryCount > 0 && (
              <span className="client-policy-pill">
                {categoryCount} {categoryCount === 1 ? "category" : "categories"}
              </span>
            )}
            {ruleCount > 0 && (
              <span className="client-policy-pill">
                {ruleCount} {ruleCount === 1 ? "rule" : "rules"}
              </span>
            )}
          </div>
        ) : (
          <span className="client-policy-default">Default</span>
        )}
      </td>
      <td
        className="col-time cell-time"
        title={c.last_seen ? new Date(c.last_seen * 1000).toLocaleString() : "Never seen"}
      >
        {formatLastSeen(c.last_seen)}
      </td>
      <td className="col-actions-4 text-right" onClick={(e) => e.stopPropagation()}>
        <div style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
          {!readOnly && (
            <button
              type="button"
              className="btn-icon-table ghost"
              title={
                c.paused ? `Resume filtering for ${c.name}` : `Pause filtering for ${c.name} (30m)`
              }
              aria-label={c.paused ? `Resume ${c.name}` : `Pause ${c.name}`}
              onClick={togglePause}
            >
              {c.paused ? <Play size={14} /> : <Pause size={14} />}
            </button>
          )}
          <button type="button" className="btn btn-sm btn-secondary" onClick={onManage}>
            <SlidersHorizontal size={13} />
            <span>{readOnly ? "Details" : "Manage"}</span>
          </button>
          {!readOnly && (
            <button
              type="button"
              className="btn-icon-table ghost"
              title={`Remove client ${c.name}`}
              aria-label={`Remove ${c.name}`}
              onClick={async () => {
                const ok = await confirmDialog({
                  title: `Remove ${c.name}?`,
                  message: `Remove ${c.name} and its client-specific bindings and rules?`,
                  confirmLabel: "Remove",
                  tone: "danger",
                });
                if (ok) del();
              }}
            >
              <Trash2 size={14} />
            </button>
          )}
        </div>
      </td>
    </tr>
  );
}

export default function Clients({ readOnly = false }: { readOnly?: boolean }) {
  const qc = useQueryClient();
  const toast = useToast();
  const confirmDialog = useConfirm();
  const clients = useQuery({ queryKey: ["clients"], queryFn: api.clients, refetchInterval: 15000 });
  const pending = useQuery({ queryKey: ["pending"], queryFn: api.pending, refetchInterval: 15000 });
  const categories = useQuery({
    queryKey: ["categories"],
    queryFn: api.categories,
    refetchInterval: 60000,
  });
  const rules = useQuery({ queryKey: ["rules"], queryFn: api.rules, refetchInterval: 60000 });
  const groupsQ = useQuery({ queryKey: ["groups"], queryFn: api.groups, refetchInterval: 60000 });

  const [view, setView] = useState<"devices" | "groups">("devices");
  const [statusFilter, setStatusFilter] = useState<StatusFilter>("all");
  const [search, setSearch] = useState("");
  const [overviewOpen, setOverviewOpen] = useState<boolean>(() => {
    try {
      const saved = localStorage.getItem(CLIENTS_OVERVIEW_STORAGE_KEY);
      return saved === null ? true : saved === "1";
    } catch {
      return true;
    }
  });
  const toggleOverview = () => {
    setOverviewOpen((prev) => {
      const next = !prev;
      try {
        localStorage.setItem(CLIENTS_OVERVIEW_STORAGE_KEY, next ? "1" : "0");
      } catch {
        // ignore storage errors
      }
      return next;
    });
  };
  const [managedId, setManagedId] = useState<string | null>(null);
  const [showAddModal, setShowAddModal] = useState(false);
  const [addName, setAddName] = useState("");
  const [addIPs, setAddIPs] = useState("");
  const [issuedToken, setIssuedToken] = useState<{ name: string; token: string } | null>(null);

  const done = () => {
    qc.invalidateQueries({ queryKey: ["clients"] });
    qc.invalidateQueries({ queryKey: ["clients-stats"] });
    qc.invalidateQueries({ queryKey: ["categories"] });
    qc.invalidateQueries({ queryKey: ["rules"] });
    qc.invalidateQueries({ queryKey: ["summary"] });
  };

  const discover = useMutation({
    mutationFn: () => api.discoverClients(),
    onSuccess: (res) => {
      done();
      toast.success(
        `Scanned ${res.checked} ${res.checked === 1 ? "device" : "devices"} (${res.duration_ms}ms) — ${res.hostnames_found} hostnames, ${res.macs_found} MACs, ${res.vendors_found} vendors`,
      );
    },
    onError: (e: Error) => toast.error(e.message || "Client discovery failed"),
  });

  const create = useMutation({
    mutationFn: () => {
      const ips = addIPs
        .split(/[\s,]+/)
        .map((s) => s.trim())
        .filter(Boolean);
      return api.createClient({ name: addName.trim(), ips });
    },
    onSuccess: (created) => {
      toast.success(`Added client "${created.name}"`);
      setAddName("");
      setAddIPs("");
      setShowAddModal(false);
      done();
      setManagedId(created.id);
    },
    onError: (e: Error) => toast.error(e.message || "Failed to add client"),
  });

  const patch = useMutation({
    mutationFn: (v: { id: string; b: Parameters<typeof api.patchClient>[1] }) =>
      api.patchClient(v.id, v.b),
    onSuccess: () => {
      toast.info("Client updated");
      done();
    },
    onError: (e: Error) => toast.error(e.message || "Failed to update client"),
  });

  const del = useMutation({
    mutationFn: api.deleteClient,
    onSuccess: () => {
      toast.info("Client removed");
      done();
    },
  });

  const togglePause = useMutation({
    mutationFn: (c: Client) => api.setClientBlocking(c.id, c.paused, c.paused ? 0 : 1800),
    onSuccess: (_, c) => {
      toast.info(c.paused ? `Resumed protection for ${c.name}` : `Paused ${c.name} for 30m`);
      done();
    },
    onError: (e: Error) => toast.error(e.message || "Failed to update protection"),
  });

  const decide = useMutation({
    mutationFn: (v: { id: string; ok: boolean }) => (v.ok ? api.approve(v.id) : api.deny(v.id)),
    onSuccess: (_, vars) => {
      qc.invalidateQueries({ queryKey: ["pending"] });
      toast.info(`Enrollment request ${vars.ok ? "approved" : "denied"}`);
      done();
    },
  });

  const newToken = async (c: Client) => {
    if (c.enrolled) {
      const ok = await confirmDialog({
        title: `Generate New Token for ${c.name}?`,
        message: `The existing token for ${c.name} will stop working immediately and the device will need the new token to reconnect.`,
        confirmLabel: "Generate Token",
        tone: "warning",
      });
      if (!ok) return;
    }
    try {
      const { token } = await api.issueToken(c.id);
      setIssuedToken({ name: c.name, token });
      done();
    } catch (e) {
      toast.error((e as Error).message);
    }
  };

  const allClients = clients.data ?? [];
  const allCats = categories.data ?? [];
  const allRules = rules.data ?? [];
  const allGroups = groupsQ.data ?? [];

  const counts = useMemo(() => {
    let online = 0;
    let offline = 0;
    let paused = 0;
    let enrolled = 0;
    const groupedIds = new Set<string>();
    for (const g of allGroups) {
      for (const id of g.clients) groupedIds.add(id);
    }
    const catClientIds = new Set<string>();
    for (const cat of allCats) {
      if (!cat.enabled) continue;
      for (const id of cat.clients ?? []) catClientIds.add(id);
    }
    const ruleClientIds = new Set<string>();
    for (const r of allRules) {
      if (r.global) continue;
      for (const id of r.clients ?? []) ruleClientIds.add(id);
    }
    let customPolicies = 0;
    for (const c of allClients) {
      if (c.online) online++;
      else offline++;
      if (c.paused) paused++;
      if (c.enrolled && !c.revoked) enrolled++;
      if (groupedIds.has(c.id) || catClientIds.has(c.id) || ruleClientIds.has(c.id)) {
        customPolicies++;
      }
    }
    return {
      all: allClients.length,
      online,
      offline,
      paused,
      protected: Math.max(0, allClients.length - paused),
      enrolled,
      customPolicies,
      pending: (pending.data ?? []).length,
    };
  }, [allClients, allGroups, allCats, allRules, pending.data]);

  const filteredClients = useMemo(() => {
    const q = search.trim().toLowerCase();
    return allClients.filter((c) => {
      if (statusFilter === "online" && !c.online) return false;
      if (statusFilter === "offline" && c.online) return false;
      if (statusFilter === "paused" && !c.paused) return false;
      if (!q) return true;
      return (
        c.name.toLowerCase().includes(q) ||
        c.id.toLowerCase().includes(q) ||
        c.ips.some((ip) => ip.toLowerCase().includes(q)) ||
        (c.mac ?? "").toLowerCase().includes(q) ||
        (c.vendor ?? "").toLowerCase().includes(q) ||
        (c.hostname ?? "").toLowerCase().includes(q) ||
        (c.device_type ?? "").toLowerCase().includes(q)
      );
    });
  }, [allClients, statusFilter, search]);

  const managedClient = managedId ? (allClients.find((c) => c.id === managedId) ?? null) : null;
  const pager = useClientPagination(filteredClients, "clients", 10);

  return (
    <div className="clients-page">
      {/* Unified Client Overview KPI Panel */}
      <section className={`panel overview-panel ${overviewOpen ? "" : "collapsed"}`}>
        <div className="qlog-insights-header">
          <div className="qlog-insights-title-wrap">
            <div className="qlog-insights-icon">
              <Laptop size={15} />
            </div>
            <h3>Client Overview</h3>
            <span className="qlog-insights-meta">
              {counts.all} {counts.all === 1 ? "device" : "devices"} · {counts.online} online ·{" "}
              {allGroups.length} {allGroups.length === 1 ? "group" : "groups"}
            </span>
          </div>

          <div className="qlog-insights-controls">
            {!readOnly && (
              <>
                <button
                  type="button"
                  className="btn btn-secondary btn-sm qlog-insights-toggle"
                  disabled={discover.isPending}
                  title="Probe LAN via mDNS, reverse PTR, Local DNS, and ARP/OUI vendor lookup"
                  onClick={() => discover.mutate()}
                >
                  <Radar size={13} className={discover.isPending ? "spin" : ""} />
                  <span>{discover.isPending ? "Discovering…" : "Discover Devices"}</span>
                </button>
                <button
                  type="button"
                  className="btn btn-primary btn-sm qlog-insights-toggle"
                  onClick={() => setShowAddModal(true)}
                >
                  <Plus size={13} />
                  <span>Add Client</span>
                </button>
              </>
            )}
            <button
              type="button"
              className="btn btn-ghost btn-sm qlog-insights-toggle"
              onClick={toggleOverview}
              aria-expanded={overviewOpen}
            >
              <ChevronUp
                size={14}
                className={`collapse-chevron ${overviewOpen ? "" : "rotated"}`}
              />
              <span>{overviewOpen ? "Hide" : "Show"}</span>
            </button>
          </div>
        </div>

        <div
          className={`panel-collapse-body ${overviewOpen ? "" : "is-collapsed"}`}
          aria-hidden={!overviewOpen}
        >
          <div className="panel-collapse-inner">
            <div className="intel-kpi-grid">
              <button
                type="button"
                className={`kpi-card kpi-card-clickable ${view === "devices" && statusFilter === "online" ? "kpi-card-active" : ""}`}
                onClick={() => {
                  setView("devices");
                  setStatusFilter(statusFilter === "online" ? "all" : "online");
                  pager.resetPage();
                }}
              >
                <div className="kpi-header">
                  <span className="kpi-title">Active Online</span>
                  <span className="kpi-icon kpi-icon-allow">
                    <Wifi size={16} />
                  </span>
                </div>
                <div className="kpi-value text-allow">{counts.online.toLocaleString()}</div>
                <div className="kpi-footer">
                  <span className="kpi-subtext">
                    {counts.offline} offline · {counts.all} total
                  </span>
                </div>
              </button>

              <button
                type="button"
                className={`kpi-card kpi-card-clickable ${view === "devices" && statusFilter === "paused" ? "kpi-card-active" : ""}`}
                onClick={() => {
                  setView("devices");
                  setStatusFilter(
                    counts.paused > 0 && statusFilter !== "paused" ? "paused" : "all",
                  );
                  pager.resetPage();
                }}
              >
                <div className="kpi-header">
                  <span className="kpi-title">Protected Devices</span>
                  <span
                    className={`kpi-icon ${counts.paused > 0 ? "kpi-icon-block" : "kpi-icon-neutral"}`}
                  >
                    <Shield size={16} />
                  </span>
                </div>
                <div className={`kpi-value ${counts.paused > 0 ? "" : "text-allow"}`}>
                  {counts.protected.toLocaleString()}
                </div>
                <div className="kpi-footer">
                  <span className="kpi-subtext">
                    {counts.paused > 0
                      ? `${counts.paused} paused right now`
                      : "All devices filtered"}
                  </span>
                </div>
              </button>

              <div className="kpi-card">
                <div className="kpi-header">
                  <span className="kpi-title">Custom Policies</span>
                  <span className="kpi-icon kpi-icon-rules">
                    <SlidersHorizontal size={16} />
                  </span>
                </div>
                <div className="kpi-value">{counts.customPolicies.toLocaleString()}</div>
                <div className="kpi-footer">
                  <span className="kpi-subtext">
                    {allCats.filter((c) => c.enabled).length} categories · {allRules.length} rules
                  </span>
                </div>
              </div>

              <button
                type="button"
                className={`kpi-card kpi-card-clickable ${view === "groups" ? "kpi-card-active" : ""}`}
                onClick={() => setView(view === "groups" ? "devices" : "groups")}
              >
                <div className="kpi-header">
                  <span className="kpi-title">Groups &amp; Enrolled</span>
                  <span className="kpi-icon kpi-icon-cache">
                    <Users size={16} />
                  </span>
                </div>
                <div className="kpi-value">{allGroups.length.toLocaleString()}</div>
                <div className="kpi-footer">
                  <span className="kpi-subtext">
                    {counts.enrolled} enrolled
                    {counts.pending > 0 ? ` · ${counts.pending} pending` : ""}
                  </span>
                </div>
              </button>
            </div>
          </div>
        </div>
      </section>

      <section className="panel">
        <div className="panel-header">
          <div className="panel-title-group">
            <div className="panel-icon-badge">
              {view === "groups" ? <Users size={18} /> : <Laptop size={18} />}
            </div>
            <div>
              <h2>{view === "groups" ? "Client Groups" : "Client Devices"}</h2>
              <p className="panel-subtitle">
                {view === "groups"
                  ? "Organize devices into policy groups for shared categories and schedules"
                  : "Manage connected and offline devices, groups, categories, and custom rules"}
              </p>
            </div>
          </div>
          <div className="clients-header-actions">
            <div className="segmented-control" role="tablist" aria-label="Clients view">
              <button
                type="button"
                role="tab"
                aria-selected={view === "devices"}
                className={`segment-btn ${view === "devices" ? "active" : ""}`}
                onClick={() => setView("devices")}
              >
                Devices ({allClients.length})
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={view === "groups"}
                className={`segment-btn ${view === "groups" ? "active" : ""}`}
                onClick={() => setView("groups")}
              >
                Groups ({allGroups.length})
              </button>
            </div>
          </div>
        </div>

        <div key={view} className="view-fade">
          {view === "groups" ? (
            <ClientGroupsPanel
              groups={allGroups}
              clients={allClients}
              categories={allCats}
              readOnly={readOnly}
            />
          ) : (
            <>
              {/* Connected / Offline filter pills + Search + Add Client */}
              <div className="client-toolbar">
                <div
                  className="client-filter-pills"
                  role="group"
                  aria-label="Filter clients by status"
                >
                  <button
                    type="button"
                    className={`client-filter-pill ${statusFilter === "all" ? "active" : ""}`}
                    onClick={() => {
                      setStatusFilter("all");
                      pager.resetPage();
                    }}
                  >
                    All <span className="pill-num">{counts.all}</span>
                  </button>
                  <button
                    type="button"
                    className={`client-filter-pill ${statusFilter === "online" ? "active" : ""}`}
                    onClick={() => {
                      setStatusFilter("online");
                      pager.resetPage();
                    }}
                  >
                    <Wifi size={12} />
                    Connected <span className="pill-num">{counts.online}</span>
                  </button>
                  <button
                    type="button"
                    className={`client-filter-pill ${statusFilter === "offline" ? "active" : ""}`}
                    onClick={() => {
                      setStatusFilter("offline");
                      pager.resetPage();
                    }}
                  >
                    <WifiOff size={12} />
                    Offline <span className="pill-num">{counts.offline}</span>
                  </button>
                  {counts.paused > 0 && (
                    <button
                      type="button"
                      className={`client-filter-pill ${statusFilter === "paused" ? "active" : ""}`}
                      onClick={() => {
                        setStatusFilter("paused");
                        pager.resetPage();
                      }}
                    >
                      <Pause size={12} />
                      Paused <span className="pill-num">{counts.paused}</span>
                    </button>
                  )}
                </div>
                <div className="clients-header-actions">
                  <div className="category-search-wrap" style={{ maxWidth: 300 }}>
                    <Search size={20} className="category-search-icon" />
                    <input
                      type="text"
                      className="form-input category-search-input"
                      placeholder="Search name, IP, MAC, or vendor…"
                      value={search}
                      onChange={(e) => {
                        setSearch(e.target.value);
                        pager.resetPage();
                      }}
                    />
                    {search && (
                      <button
                        type="button"
                        className="clear-search-btn"
                        aria-label="Clear search"
                        onClick={() => {
                          setSearch("");
                          pager.resetPage();
                        }}
                      >
                        ×
                      </button>
                    )}
                  </div>
                </div>
              </div>

              {!!pending.data?.length && (
                <div
                  className="panel"
                  style={{ background: "var(--panel-card)", marginBottom: "var(--panel-gap)" }}
                >
                  <h3 style={{ margin: "0 0 10px", fontSize: 14 }}>Devices Waiting for Approval</h3>
                  <div className="table-responsive">
                    <table className="modern-table fixed-table clients-table">
                      <tbody>
                        {pending.data.map((p) => (
                          <tr key={p.id}>
                            <td className="col-fluid" title={p.name || p.id}>
                              <strong>{p.name || p.id}</strong>
                            </td>
                            <td className="col-client">
                              <code>{p.ip}</code>
                            </td>
                            <td className="col-time cell-time">
                              {new Date(p.at * 1000).toLocaleTimeString()}
                            </td>
                            <td className="col-actions-4 text-right">
                              <button
                                className="btn btn-sm btn-primary"
                                onClick={() => decide.mutate({ id: p.id, ok: true })}
                                style={{ marginRight: 6 }}
                              >
                                <Check size={13} />
                                <span>Approve</span>
                              </button>
                              <button
                                className="btn btn-sm btn-ghost"
                                onClick={() => decide.mutate({ id: p.id, ok: false })}
                              >
                                <X size={13} />
                                <span>Deny</span>
                              </button>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </div>
              )}

              {patch.error && <p className="error">{(patch.error as Error).message}</p>}

              {clients.isPending && !clients.data ? (
                <GhostTableBlock
                  rows={6}
                  tableClassName="modern-table fixed-table clients-table"
                  columns={[
                    { width: "72%", className: "col-fluid" },
                    { width: 110, className: "col-scope" },
                    { width: 68, className: "col-time" },
                    { width: 110, align: "right", className: "col-actions-4" },
                  ]}
                />
              ) : !allClients.length ? (
                <p className="empty">
                  No clients yet. Devices appear automatically when they query DNS, or click{" "}
                  <strong>Add Client</strong> to pre-configure an offline device.
                </p>
              ) : !filteredClients.length ? (
                <p className="empty">No clients match the current filter.</p>
              ) : (
                <>
                  <div className="table-responsive">
                    <table className="modern-table fixed-table clients-table">
                      <thead>
                        <tr>
                          <th className="col-fluid">Device</th>
                          <th className="col-scope">Policy</th>
                          <th className="col-time">Last Active</th>
                          <th className="col-actions-4 text-right">Actions</th>
                        </tr>
                      </thead>
                      <tbody>
                        {pager.pageItems.map((c) => {
                          const catCount = allCats.filter(
                            (cat) => cat.enabled && !cat.global && cat.clients.includes(c.id),
                          ).length;
                          const ruleCount = allRules.filter(
                            (r) => !r.global && r.clients.includes(c.id),
                          ).length;
                          const memberGroups = allGroups.filter((g) => g.clients.includes(c.id));
                          return (
                            <Row
                              key={c.id}
                              c={c}
                              categoryCount={catCount}
                              ruleCount={ruleCount}
                              memberGroups={memberGroups}
                              readOnly={readOnly}
                              del={() => del.mutate(c.id)}
                              togglePause={() => togglePause.mutate(c)}
                              onManage={() => setManagedId(c.id)}
                            />
                          );
                        })}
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
                </>
              )}
            </>
          )}
        </div>

        {/* Manage Client Modal (Overview & IPs, Categories, Rules, Access) */}
        <ClientManageModal
          client={managedClient}
          categories={allCats}
          rules={allRules}
          memberGroups={
            managedClient ? allGroups.filter((g) => g.clients.includes(managedClient.id)) : []
          }
          readOnly={readOnly}
          onClose={() => setManagedId(null)}
          onChanged={done}
          onIssueToken={newToken}
        />

        {/* Add Offline / Pre-Configured Client Modal */}
        <Modal
          isOpen={showAddModal}
          onClose={() => setShowAddModal(false)}
          title="Add Client Device"
        >
          <div className="token-modal-content">
            <p className="modal-description">
              Pre-register a device (even while offline) so you can assign per-client categories and
              custom allow/deny rules ahead of time.
            </p>
            <div className="form-field">
              <label>Device Name</label>
              <input
                className="form-input"
                placeholder="e.g. Kids iPad, Living Room TV, Office Mac"
                value={addName}
                onChange={(e) => setAddName(e.target.value)}
              />
            </div>
            <div className="form-field" style={{ marginTop: 10 }}>
              <label>IP Address(es) (optional, comma-separated)</label>
              <input
                className="form-input"
                placeholder="e.g. 192.168.1.45"
                value={addIPs}
                onChange={(e) => setAddIPs(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && addName.trim()) create.mutate();
                }}
              />
            </div>
            <div className="modal-actions" style={{ marginTop: 16 }}>
              <button
                type="button"
                className="btn btn-secondary"
                onClick={() => setShowAddModal(false)}
              >
                Cancel
              </button>
              <button
                type="button"
                className="btn btn-primary"
                disabled={!addName.trim() || create.isPending}
                onClick={() => create.mutate()}
              >
                <Plus size={14} />
                <span>Add &amp; Configure</span>
              </button>
            </div>
          </div>
        </Modal>

        {/* New Token Modal */}
        <Modal
          isOpen={issuedToken !== null}
          onClose={() => setIssuedToken(null)}
          title={`New Token for ${issuedToken?.name ?? ""}`}
        >
          <div>
            <p className="modal-description">
              This token is displayed only once. Copy it now and provide it to the client device:
            </p>
            <input
              readOnly
              className="form-input"
              value={issuedToken?.token ?? ""}
              onClick={(e) => (e.target as HTMLInputElement).select()}
            />
            <div className="modal-actions">
              <button
                className="btn btn-primary"
                onClick={async () => {
                  if (issuedToken) {
                    const ok = await copyToClipboard(issuedToken.token);
                    if (ok) {
                      toast.success("Token copied to clipboard");
                    } else {
                      toast.error("Could not copy token — select and copy manually");
                    }
                  }
                  setIssuedToken(null);
                }}
              >
                Copy &amp; Close
              </button>
            </div>
          </div>
        </Modal>
      </section>
    </div>
  );
}
