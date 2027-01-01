import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, Client, Rule } from "../api";
import { useToast } from "../components/Toast";
import Select from "../components/Select";
import Pagination, { useClientPagination } from "../components/Pagination";
import { GhostTableBlock } from "../components/Ghost";
import {
  SlidersHorizontal,
  Trash2,
  Plus,
  Globe,
  Laptop,
  ChevronDown,
  Check,
  AlertTriangle,
  Search,
} from "lucide-react";

const typeOf = (p: string) =>
  p.length > 2 && p.startsWith("/") && p.endsWith("/")
    ? "Regex"
    : p.includes("*")
      ? "Wildcard"
      : "Domain";

type Patch = { global?: boolean; add?: string[]; remove?: string[] };

function Scope({
  rule,
  clients,
  patch,
}: {
  rule: Rule;
  clients: Client[];
  patch: (b: Patch) => void;
}) {
  const [open, setOpen] = useState(false);
  const [pos, setPos] = useState<{ top: number; left: number; openUp: boolean }>({
    top: 0,
    left: 0,
    openUp: false,
  });
  const btnRef = useRef<HTMLButtonElement>(null);
  const popRef = useRef<HTMLDivElement>(null);

  const byId = new Map(clients.map((c) => [c.id, c.name]));
  const selectedNames = rule.clients.map((id) => byId.get(id) ?? id);

  // Merge known clients with any client IDs still attached to this rule.
  const allClients: { id: string; name: string }[] = [
    ...clients.map((c) => ({ id: c.id, name: c.name })),
    ...rule.clients.filter((id) => !byId.has(id)).map((id) => ({ id, name: id })),
  ];

  const updatePos = () => {
    const el = btnRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const menuW = 248;
    const estH = Math.min(300, 96 + Math.max(allClients.length, 1) * 34);
    const spaceBelow = window.innerHeight - rect.bottom;
    const openUp = spaceBelow < estH && rect.top > estH;
    const left = Math.max(12, Math.min(rect.left, window.innerWidth - menuW - 12));
    setPos({
      top: openUp ? rect.top - 6 : rect.bottom + 6,
      left,
      openUp,
    });
  };

  useEffect(() => {
    if (!open) return;
    updatePos();
    const onDocDown = (e: MouseEvent) => {
      const t = e.target as Node;
      if (btnRef.current?.contains(t) || popRef.current?.contains(t)) return;
      setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    const onScroll = (e: Event) => {
      if (popRef.current?.contains(e.target as Node)) return;
      setOpen(false);
    };
    const onResize = () => setOpen(false);
    document.addEventListener("mousedown", onDocDown);
    document.addEventListener("keydown", onKey);
    window.addEventListener("scroll", onScroll, true);
    window.addEventListener("resize", onResize);
    return () => {
      document.removeEventListener("mousedown", onDocDown);
      document.removeEventListener("keydown", onKey);
      window.removeEventListener("scroll", onScroll, true);
      window.removeEventListener("resize", onResize);
    };
  }, [open, allClients.length]);

  const toggleClient = (cid: string) => {
    if (rule.global) {
      // Switching directly from global -> this single client in one click.
      const remove = rule.clients.filter((id) => id !== cid);
      patch({
        global: false,
        add: [cid],
        ...(remove.length ? { remove } : {}),
      });
      return;
    }
    if (rule.clients.includes(cid)) {
      patch({ remove: [cid] });
    } else {
      patch({ add: [cid] });
    }
  };

  let triggerClass = "scope-trigger";
  let label = "";
  let title = "Click to change which clients this rule applies to";
  if (rule.global) {
    triggerClass += " all";
    label = "All clients";
    title = "Applies to all clients — click to limit to specific clients";
  } else if (selectedNames.length === 0) {
    triggerClass += " warn";
    label = "No clients";
    title = "Inactive (no clients selected) — click to pick clients or apply to all";
  } else {
    triggerClass += " scoped";
    const extra = selectedNames.length - 1;
    label = extra > 0 ? `${selectedNames[0]} +${extra}` : selectedNames[0];
    title = `Applies to: ${selectedNames.join(", ")} — click to edit`;
  }

  return (
    <>
      <button
        ref={btnRef}
        type="button"
        className={`${triggerClass}${open ? " open" : ""}`}
        aria-haspopup="menu"
        aria-expanded={open}
        title={title}
        onClick={() => setOpen((v) => !v)}
      >
        {rule.global ? (
          <Globe size={12} />
        ) : selectedNames.length === 0 ? (
          <AlertTriangle size={12} />
        ) : (
          <Laptop size={12} />
        )}
        <span className="scope-trigger-label">{label}</span>
        <ChevronDown size={12} className="scope-trigger-caret" />
      </button>

      {open &&
        createPortal(
          <div
            ref={popRef}
            className="scope-popover"
            role="menu"
            style={{
              top: pos.top,
              left: pos.left,
              transform: pos.openUp ? "translateY(-100%)" : undefined,
            }}
          >
            <button
              type="button"
              role="menuitemradio"
              aria-checked={rule.global}
              className={`scope-option${rule.global ? " active" : ""}`}
              onClick={() => {
                if (!rule.global) patch({ global: true });
                setOpen(false);
              }}
            >
              <Globe size={14} className="scope-option-icon" />
              <span className="scope-option-text">
                <span>All clients</span>
                <span className="scope-option-sub">Apply to every device</span>
              </span>
              {rule.global && <Check size={14} className="scope-option-check" />}
            </button>

            <div className="scope-divider" />
            <div className="scope-section-label">Limit to clients</div>

            {allClients.length === 0 ? (
              <div className="scope-empty">No clients detected yet</div>
            ) : (
              <div className="scope-client-list">
                {allClients.map((c) => {
                  const checked = !rule.global && rule.clients.includes(c.id);
                  return (
                    <button
                      key={c.id}
                      type="button"
                      role="menuitemcheckbox"
                      aria-checked={checked}
                      className={`scope-option${checked ? " active" : ""}`}
                      onClick={() => toggleClient(c.id)}
                    >
                      <span className={`scope-checkbox${checked ? " checked" : ""}`}>
                        {checked && <Check size={11} strokeWidth={3} />}
                      </span>
                      <span className="scope-client-name">{c.name}</span>
                    </button>
                  );
                })}
              </div>
            )}
          </div>,
          document.body,
        )}
    </>
  );
}

export default function Rules({ standalone = false, readOnly = false }: { standalone?: boolean; readOnly?: boolean }) {
  const qc = useQueryClient();
  const toast = useToast();
  const [domain, setDomain] = useState("");
  const [kind, setKind] = useState<Rule["kind"]>("deny");
  const [all, setAll] = useState(true);
  const [picked, setPicked] = useState<string[]>([]);
  const rules = useQuery({ queryKey: ["rules"], queryFn: api.rules, refetchInterval: 30000 });
  const clients = useQuery({
    queryKey: ["clients"],
    queryFn: api.clients,
    enabled: !standalone,
    refetchInterval: 60000,
  });

  const [searchQuery, setSearchQuery] = useState("");
  const [actionFilter, setActionFilter] = useState("");
  const [clientFilter, setClientFilter] = useState("");

  const done = () => {
    qc.invalidateQueries({ queryKey: ["rules"] });
    qc.invalidateQueries({ queryKey: ["summary"] });
  };

  const applyAll = standalone || all;

  const add = useMutation({
    mutationFn: () =>
      api.addRule(
        applyAll
          ? { domain: domain.trim(), kind, scope: "all" }
          : { domain: domain.trim(), kind, scope: "clients", clients: picked },
      ),
    onSuccess: () => {
      toast.success(`Rule created: ${kind === "allow" ? "Allowed" : "Blocked"} ${domain.trim()}`);
      setDomain("");
      done();
    },
    onError: (err: Error) => {
      toast.error(err.message || "Failed to add rule");
    },
  });

  const patch = useMutation({
    mutationFn: (v: { id: number; b: Patch }) => api.patchRule(v.id, v.b),
    onSuccess: () => {
      toast.info("Rule scope updated");
      done();
    },
  });

  const del = useMutation({
    mutationFn: api.deleteRule,
    onSuccess: () => {
      toast.info("Rule deleted");
      done();
    },
  });

  // Simple fuzzy search helper: checks if characters appear in order in the target string
  const fuzzyMatch = (text: string, query: string) => {
    const t = text.toLowerCase();
    const q = query.toLowerCase();
    let qIdx = 0;
    for (let i = 0; i < t.length; i++) {
      if (t[i] === q[qIdx]) {
        qIdx++;
      }
      if (qIdx === q.length) return true;
    }
    return false;
  };

  const list = clients.data ?? [];
  const selectedFilterClient =
    clientFilter && clientFilter !== "__global__"
      ? list.find((c) => c.id === clientFilter) ?? null
      : null;

  const handleClientFilterChange = (val: string) => {
    setClientFilter(val);
    if (val && val !== "__global__") {
      setAll(false);
      setPicked([val]);
    } else {
      setAll(true);
    }
  };

  // Filter the data
  const filteredRules = (rules.data || []).filter((rule: Rule) => {
    // Search filter (checks pattern/domain)
    const matchesSearch = searchQuery ? fuzzyMatch(rule.domain || "", searchQuery) : true;

    // Action filter (allow / deny)
    const matchesAction = actionFilter
      ? rule.kind?.toLowerCase() === actionFilter.toLowerCase()
      : true;

    // Client scope filter
    const matchesClient =
      !clientFilter
        ? true
        : clientFilter === "__global__"
          ? rule.global
          : !rule.global && rule.clients.includes(clientFilter);

    return matchesSearch && matchesAction && matchesClient;
  });

  const pager = useClientPagination(filteredRules, "rules", 10);

  return (
    <section className="panel">
      <div className="panel-header">
        <div className="panel-title-group">
          <div className="panel-icon-badge">
            <SlidersHorizontal size={18} />
          </div>
          <div>
            <h2>Allow & Deny Rules</h2>
            <p className="panel-subtitle">Custom filtering overrides and domain whitelists</p>
          </div>
        </div>
      </div>

      <div className="hint" style={{ marginBottom: 16 }}>
        <p>An allow rule overrides every blocklist and deny rule. Patterns:</p>
        <ul>
          <li>
            <code>example.com</code> matches the domain and all its subdomains.
          </li>
          <li>
            <code>*.example.com</code> or <code>ads*.example.com</code>: <code>*</code> matches any
            characters, including dots.
          </li>
          <li>
            <code>/^(metrics|telemetry)\d*\./</code>: a regular expression between slashes.
          </li>
        </ul>
      </div>

      {!readOnly && (
        <div className="bar">
          <input
            className="grow form-input"
            placeholder="example.com, *.example.com or /regex/"
            value={domain}
            onChange={(e) => setDomain(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && domain.trim() && (applyAll || picked.length)) {
                add.mutate();
              }
            }}
          />
          <Select
            ariaLabel="Rule action"
            value={kind}
            onChange={(v) => setKind(v as Rule["kind"])}
            options={[
              { value: "deny", label: "Deny" },
              { value: "allow", label: "Allow" },
            ]}
          />
          {!standalone && (
            <Select
              ariaLabel="Rule scope"
              value={all ? "all" : "some"}
              onChange={(v) => setAll(v === "all")}
              options={[
                { value: "all", label: "For all clients" },
                { value: "some", label: "For selected clients" },
              ]}
            />
          )}
          <button
            className="btn btn-primary"
            disabled={!domain.trim() || (!applyAll && !picked.length) || add.isPending}
            onClick={() => add.mutate()}
          >
            <Plus size={14} />
            <span>Add rule</span>
          </button>
        </div>
      )}

      {!readOnly && !standalone && !all && (
        <div className="bar" style={{ marginTop: 8 }}>
          {!list.length ? (
            <span className="hint" style={{ fontSize: 12.5 }}>
              No clients yet — add one on the Clients tab to target a specific device.
            </span>
          ) : (
            list.map((c) => (
              <label key={c.id} className="chip pick">
                <input
                  type="checkbox"
                  checked={picked.includes(c.id)}
                  onChange={(e) =>
                    setPicked(
                      e.target.checked ? [...picked, c.id] : picked.filter((x) => x !== c.id),
                    )
                  }
                />{" "}
                <span
                  className={`inline-status-dot ${c.online ? "online" : "offline"}`}
                  title={c.online ? "Online" : "Offline"}
                />
                {c.name}
              </label>
            ))
          )}
        </div>
      )}

      {add.error && <p className="error">{(add.error as Error).message}</p>}
      {patch.error && <p className="error">{(patch.error as Error).message}</p>}

      {rules.isPending && !rules.data ? (
        <GhostTableBlock
          rows={6}
          columns={[
            { width: "76%", className: "col-fluid" },
            { width: 72, className: "col-badge" },
            { width: 96, className: "col-scope" },
            { width: 64, align: "right", className: "col-actions-2" },
          ]}
        />
      ) : !rules.data?.length ? (
        <p className="empty">No custom rules yet.</p>
      ) : (
        <div style={{ marginTop: 18 }}>
          <div className="table-toolbar">
            <div className="rules-toolbar-title">
              <span>{selectedFilterClient ? `Rules for ${selectedFilterClient.name}` : "Custom Rules"}</span>
              <span className="rules-toolbar-count">
                {filteredRules.length === rules.data.length
                  ? `${rules.data.length}`
                  : `${filteredRules.length} of ${rules.data.length}`}
              </span>
            </div>

            <div className="rules-toolbar-controls">
              <div className="search-input-wrapper">
                <Search size={14} className="search-icon" />
                <input
                  type="text"
                  className="search-input"
                  placeholder="Search domains…"
                  value={searchQuery}
                  onChange={(e) => {
                    setSearchQuery(e.target.value);
                    pager.resetPage();
                  }}
                />
                {searchQuery && (
                  <button
                    type="button"
                    className="clear-search-btn"
                    aria-label="Clear search"
                    onClick={() => {
                      setSearchQuery("");
                      pager.resetPage();
                    }}
                  >
                    ×
                  </button>
                )}
              </div>

              {!standalone && (
                <Select
                  ariaLabel="Filter by client"
                  value={clientFilter}
                  onChange={(v) => {
                    handleClientFilterChange(v);
                    pager.resetPage();
                  }}
                  options={[
                    { value: "", label: "All Clients & Global" },
                    { value: "__global__", label: "Global Rules Only" },
                    ...list.map((c) => ({
                      value: c.id,
                      label: `${c.name} (${c.online ? "Online" : "Offline"})`,
                    })),
                  ]}
                />
              )}

              <Select
                ariaLabel="Filter by action"
                value={actionFilter}
                onChange={(v) => {
                  setActionFilter(v);
                  pager.resetPage();
                }}
                options={[
                  { value: "", label: "All Actions" },
                  { value: "allow", label: "Allow" },
                  { value: "deny", label: "Deny" },
                ]}
              />
            </div>
          </div>

          <div className="table-responsive">
            <table className="modern-table fixed-table">
            <thead>
              <tr>
                <th className="col-fluid">Pattern</th>
                <th className="col-type">Type</th>
                <th className="col-badge">Action</th>
                {!standalone && <th className="col-scope">Applies to</th>}
                <th className="col-actions-1 text-right">Actions</th>
              </tr>
            </thead>
            <tbody>
              {pager.pageItems.map((r) => (
                <tr key={r.id}>
                  <td className="domain cell-domain col-fluid" title={r.domain}>
                    <code>{r.domain}</code>
                  </td>
                  <td className="col-type">
                    <span className="qtype-badge">{typeOf(r.domain)}</span>
                  </td>
                  <td className="col-badge">
                    {r.kind === "allow" ? (
                      <span className="badge badge-allow">Allow</span>
                    ) : (
                      <span className="badge badge-block">Deny</span>
                    )}
                  </td>
                  {!standalone && (
                    <td className="col-scope">
                      <Scope rule={r} clients={list} patch={(b) => patch.mutate({ id: r.id, b })} />
                    </td>
                  )}
                  <td className="col-actions-1 text-right">
                    {!readOnly && (
                      <button
                        className="btn-icon-table ghost"
                        title={
                          selectedFilterClient && !r.global && r.clients.length > 1
                            ? `Remove ${selectedFilterClient.name} from this rule`
                            : "Delete rule"
                        }
                        onClick={() => {
                          if (selectedFilterClient && !r.global && r.clients.length > 1) {
                            patch.mutate({ id: r.id, b: { remove: [selectedFilterClient.id] } });
                          } else {
                            del.mutate(r.id);
                          }
                        }}
                      >
                        <Trash2 size={14} />
                      </button>
                    )}
                  </td>
                </tr>
              ))}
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
      )}
    </section>
  );
}
