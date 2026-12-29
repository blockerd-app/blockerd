import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, UpstreamsConfig } from "../api";
import Modal from "../components/Modal";
import { useToast } from "../components/Toast";
import {
  AlertTriangle,
  ArrowDown,
  ArrowRight,
  ArrowUp,
  Check,
  GripVertical,
  Info,
  Lock,
  Pencil,
  Plus,
  RotateCcw,
  Server,
  ShieldCheck,
  Trash2,
  X,
} from "lucide-react";

const PRESETS: { label: string; value: string; doh: boolean }[] = [
  { label: "Cloudflare DoH", value: "https://cloudflare-dns.com/dns-query", doh: true },
  { label: "Quad9 DoH", value: "https://dns.quad9.net/dns-query", doh: true },
  { label: "Google DoH", value: "https://dns.google/dns-query", doh: true },
  { label: "AdGuard DoH", value: "https://dns.adguard-dns.com/dns-query", doh: true },
  { label: "Cloudflare 1.1.1.1", value: "1.1.1.1:53", doh: false },
  { label: "Quad9 9.9.9.9", value: "9.9.9.9:53", doh: false },
  { label: "Google 8.8.8.8", value: "8.8.8.8:53", doh: false },
];

const isDoH = (u: string) => u.startsWith("https://") || u.startsWith("http://");

function sameList(a: string[], b: string[]) {
  return a.length === b.length && a.every((v, i) => v === b[i]);
}

interface UpstreamsProps {
  serverMode?: boolean;
  onNavigate?: (tab: string) => void;
}

export default function Upstreams({ serverMode = false, onNavigate }: UpstreamsProps = {}) {
  const qc = useQueryClient();
  const toast = useToast();

  const [newAddr, setNewAddr] = useState("");
  const [editIdx, setEditIdx] = useState<number | null>(null);
  const [editVal, setEditVal] = useState("");
  const [dragIdx, setDragIdx] = useState<number | null>(null);
  const [overIdx, setOverIdx] = useState<number | null>(null);
  const [confirmReset, setConfirmReset] = useState(false);

  const q = useQuery({
    queryKey: ["upstreams"],
    queryFn: api.upstreams,
  });

  const save = useMutation({
    mutationFn: ({ next }: { next: string[]; message: string }) => api.setUpstreams(next),
    onSuccess: (data: UpstreamsConfig, vars) => {
      qc.setQueryData(["upstreams"], data);
      qc.invalidateQueries({ queryKey: ["cache"] });
      toast.success(vars.message);
    },
    onError: (err: Error) => {
      toast.error(err.message || "Failed to update upstream DNS servers");
    },
  });

  const reset = useMutation({
    mutationFn: api.resetUpstreams,
    onSuccess: (data: UpstreamsConfig) => {
      qc.setQueryData(["upstreams"], data);
      qc.invalidateQueries({ queryKey: ["cache"] });
      setEditIdx(null);
      setConfirmReset(false);
      toast.info("Restored default upstream DNS servers");
    },
    onError: (err: Error) => {
      toast.error(err.message || "Failed to reset upstream DNS servers");
    },
  });

  const custom = q.data?.upstreams ?? [];
  const system = q.data?.system ?? [];
  const defaults = q.data?.defaults ?? [];
  const canReset = defaults.length > 0 && !sameList(custom, defaults);

  const addServer = (raw: string) => {
    const trimmed = raw.trim();
    if (!trimmed || save.isPending) return;
    save.mutate(
      { next: [...custom, trimmed], message: `Added upstream ${trimmed}` },
      {
        onSuccess: () => {
          if (raw === newAddr) setNewAddr("");
        },
      },
    );
  };

  const removeServer = (idx: number) => {
    if (save.isPending) return;
    const removed = custom[idx];
    const next = custom.filter((_, i) => i !== idx);
    if (editIdx === idx) setEditIdx(null);
    save.mutate({ next, message: `Removed upstream ${removed}` });
  };

  const moveServer = (from: number, to: number) => {
    if (save.isPending || from === to || to < 0 || to >= custom.length) return;
    const next = [...custom];
    const [item] = next.splice(from, 1);
    next.splice(to, 0, item);
    setEditIdx(null);
    save.mutate({ next, message: `Updated upstream priority order` });
  };

  const startEdit = (idx: number) => {
    setEditIdx(idx);
    setEditVal(custom[idx]);
  };

  const commitEdit = () => {
    if (editIdx === null || save.isPending) return;
    const trimmed = editVal.trim();
    if (!trimmed) return;
    if (trimmed === custom[editIdx]) {
      setEditIdx(null);
      return;
    }
    const next = custom.map((v, i) => (i === editIdx ? trimmed : v));
    save.mutate(
      { next, message: `Updated upstream to ${trimmed}` },
      { onSuccess: () => setEditIdx(null) },
    );
  };

  const availablePresets = PRESETS.filter((p) => !custom.includes(p.value));

  return (
    <div className="upstreams-layout">
      {/* Custom Upstream DNS Servers (Editable & Reorderable) */}
      <section className="panel">
        <div className="panel-header">
          <div className="panel-title-group">
            <div className="panel-icon-badge">
              <Server size={18} />
            </div>
            <div>
              <h2>Custom Upstream DNS Servers</h2>
              <p className="panel-subtitle">
                Queried first in priority order (#1 primary). Drag rows or use the arrows to
                reorder.
              </p>
            </div>
          </div>
          {canReset && (
            <button
              type="button"
              className="btn btn-secondary"
              disabled={reset.isPending || save.isPending}
              onClick={() => setConfirmReset(true)}
              title={`Reset to startup defaults (${defaults.join(", ")})`}
            >
              <RotateCcw size={14} />
              <span>Reset defaults</span>
            </button>
          )}
        </div>

        <div className="bar">
          <input
            className="grow form-input"
            placeholder="e.g. 1.1.1.1, 9.9.9.9:53, or https://cloudflare-dns.com/dns-query"
            value={newAddr}
            onChange={(e) => setNewAddr(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && newAddr.trim() && !save.isPending) {
                addServer(newAddr);
              }
            }}
          />
          <button
            type="button"
            className="btn btn-primary"
            disabled={!newAddr.trim() || save.isPending}
            onClick={() => addServer(newAddr)}
          >
            <Plus size={14} />
            <span>Add server</span>
          </button>
        </div>

        {availablePresets.length > 0 && (
          <div className="upstream-presets">
            <span className="upstream-presets-label">Quick add:</span>
            {availablePresets.map((p) => (
              <button
                key={p.value}
                type="button"
                className="upstream-preset-chip"
                disabled={save.isPending}
                onClick={() => addServer(p.value)}
                title={p.value}
              >
                <Plus size={12} />
                <span>{p.label}</span>
              </button>
            ))}
          </div>
        )}

        {save.error && <p className="error">{(save.error as Error).message}</p>}

        {q.isLoading ? (
          <div className="loading-container" style={{ minHeight: "16vh" }}>
            <div className="loading-spinner" />
            <p className="loading-text">Loading upstream servers…</p>
          </div>
        ) : !custom.length ? (
          <p className="empty">
            No custom upstream servers configured.
            {system.length > 0
              ? " Queries will use the System DNS servers below."
              : " Add at least one upstream DNS server above."}
          </p>
        ) : (
          <div className="upstream-list" role="list">
            {custom.map((addr, idx) => {
              const editing = editIdx === idx;
              const isLastRequired = custom.length === 1 && system.length === 0;
              return (
                <div
                  key={`${addr}-${idx}`}
                  role="listitem"
                  draggable={!editing && !save.isPending}
                  onDragStart={() => setDragIdx(idx)}
                  onDragOver={(e) => {
                    e.preventDefault();
                    if (dragIdx !== null && dragIdx !== idx) setOverIdx(idx);
                  }}
                  onDragLeave={() => {
                    if (overIdx === idx) setOverIdx(null);
                  }}
                  onDrop={(e) => {
                    e.preventDefault();
                    if (dragIdx !== null && dragIdx !== idx) {
                      moveServer(dragIdx, idx);
                    }
                    setDragIdx(null);
                    setOverIdx(null);
                  }}
                  onDragEnd={() => {
                    setDragIdx(null);
                    setOverIdx(null);
                  }}
                  className={`upstream-row ${dragIdx === idx ? "dragging" : ""} ${overIdx === idx ? "drag-over" : ""}`}
                >
                  <span
                    className="upstream-handle"
                    title="Drag to reorder"
                    aria-hidden="true"
                  >
                    <GripVertical size={16} />
                  </span>

                  <span className={`upstream-rank ${idx === 0 ? "primary" : ""}`}>
                    #{idx + 1}
                  </span>

                  <div className="upstream-main">
                    {editing ? (
                      <div className="upstream-edit-inline">
                        <input
                          type="text"
                          className="form-input grow"
                          value={editVal}
                          autoFocus
                          onChange={(e) => setEditVal(e.target.value)}
                          onKeyDown={(e) => {
                            if (e.key === "Enter") commitEdit();
                            if (e.key === "Escape") setEditIdx(null);
                          }}
                        />
                        <button
                          type="button"
                          className="btn btn-sm btn-primary"
                          disabled={!editVal.trim() || save.isPending}
                          onClick={commitEdit}
                          title="Save"
                        >
                          <Check size={14} />
                          <span>Save</span>
                        </button>
                        <button
                          type="button"
                          className="btn btn-sm btn-ghost"
                          onClick={() => setEditIdx(null)}
                          title="Cancel"
                        >
                          <X size={14} />
                        </button>
                      </div>
                    ) : (
                      <div className="upstream-info">
                        <code className="upstream-addr">{addr}</code>
                        <div className="upstream-badges">
                          {idx === 0 && <span className="badge badge-allow">Primary</span>}
                          {isDoH(addr) ? (
                            <span className="badge badge-allow">
                              <ShieldCheck size={11} />
                              DoH (Encrypted)
                            </span>
                          ) : (
                            <span className="badge badge-neutral">UDP / TCP</span>
                          )}
                        </div>
                      </div>
                    )}
                  </div>

                  {!editing && (
                    <div className="upstream-actions">
                      <button
                        type="button"
                        className="btn-icon-table ghost"
                        title="Move up"
                        aria-label={`Move ${addr} up`}
                        disabled={idx === 0 || save.isPending}
                        onClick={() => moveServer(idx, idx - 1)}
                      >
                        <ArrowUp size={14} />
                      </button>
                      <button
                        type="button"
                        className="btn-icon-table ghost"
                        title="Move down"
                        aria-label={`Move ${addr} down`}
                        disabled={idx === custom.length - 1 || save.isPending}
                        onClick={() => moveServer(idx, idx + 1)}
                      >
                        <ArrowDown size={14} />
                      </button>
                      <button
                        type="button"
                        className="btn-icon-table ghost"
                        title="Edit server"
                        aria-label={`Edit ${addr}`}
                        disabled={save.isPending}
                        onClick={() => startEdit(idx)}
                      >
                        <Pencil size={14} />
                      </button>
                      <button
                        type="button"
                        className="btn-icon-table ghost"
                        title={
                          isLastRequired
                            ? "At least one upstream is required when no system DNS is detected"
                            : "Remove server"
                        }
                        aria-label={`Remove ${addr}`}
                        disabled={isLastRequired || save.isPending}
                        onClick={() => removeServer(idx)}
                      >
                        <Trash2 size={14} />
                      </button>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </section>

      {/* System DNS Servers (Read-Only Fallback) */}
      <section className="panel upstream-system-panel">
        <div className="panel-header">
          <div className="panel-title-group">
            <div className="panel-icon-badge">
              <Lock size={17} />
            </div>
            <div>
              <h2>System DNS Servers</h2>
              <p className="panel-subtitle">
                Auto-detected OS resolvers used automatically as fallback when custom upstreams fail
                or return no answer (e.g., local or office network hosts)
              </p>
            </div>
          </div>
          <span className="badge badge-neutral">
            <Lock size={11} />
            {serverMode && !system.length ? "Disabled in Server mode" : "Read-only"}
          </span>
        </div>

        {!system.length ? (
          serverMode ? (
            <div className="upstream-server-note">
              <div className="upstream-server-note-icon">
                <Info size={16} />
              </div>
              <div className="upstream-server-note-body">
                <strong>Disabled in Server mode to prevent DNS forwarding loops</strong>
                <p>
                  On a LAN DNS server, the host&apos;s OS resolvers (<code>/etc/resolv.conf</code>)
                  often include your router or BlockerD itself. Automatic fallback to OS resolvers
                  is disabled so queries never loop. Use{" "}
                  <strong>Custom Upstream DNS Servers</strong> above for internet resolution, or
                  configure <strong>Local DNS → Conditional Forwarding</strong> for internal/LAN
                  domains.
                </p>
              </div>
              {onNavigate && (
                <button
                  type="button"
                  className="btn btn-secondary btn-sm upstream-server-note-btn"
                  onClick={() => onNavigate("Local DNS")}
                >
                  <span>Local DNS</span>
                  <ArrowRight size={13} />
                </button>
              )}
            </div>
          ) : (
            <p className="empty" style={{ margin: 0 }}>
              No OS system DNS resolvers detected.
            </p>
          )
        ) : (
          <div className="upstream-list">
            {system.map((addr, idx) => (
              <div key={`${addr}-${idx}`} className="upstream-row readonly">
                <span className="upstream-rank">S{idx + 1}</span>
                <div className="upstream-main">
                  <div className="upstream-info">
                    <code className="upstream-addr">{addr}</code>
                    <span className="badge badge-neutral">System Fallback</span>
                  </div>
                </div>
                <span className="upstream-lock-icon" title="Managed by operating system">
                  <Lock size={14} />
                </span>
              </div>
            ))}
          </div>
        )}
      </section>

      <Modal
        isOpen={confirmReset}
        onClose={() => !reset.isPending && setConfirmReset(false)}
        title="Reset Upstream DNS Servers?"
      >
        <div className="confirm-dialog-content">
          <div className="confirm-dialog-lead">
            <div className="confirm-warning-icon">
              <AlertTriangle size={26} color="var(--warning)" />
            </div>
            <p className="modal-description" style={{ margin: 0 }}>
              This will replace your custom upstream list with the server&apos;s startup defaults and
              flush the DNS cache:
            </p>
          </div>
          <div className="upstream-reset-defaults">
            {defaults.map((addr, idx) => (
              <div key={addr} className="upstream-reset-row">
                <span className="upstream-reset-rank">#{idx + 1}</span>
                <span className="upstream-reset-addr">{addr}</span>
                <span className={`badge ${idx === 0 ? "badge-allow" : "badge-neutral"}`}>
                  {idx === 0 ? "Primary" : isDoH(addr) ? "DoH" : "Fallback"}
                </span>
              </div>
            ))}
          </div>
          <div className="modal-actions">
            <button
              type="button"
              className="btn btn-secondary"
              onClick={() => setConfirmReset(false)}
              disabled={reset.isPending}
            >
              Cancel
            </button>
            <button
              type="button"
              className="btn btn-danger"
              onClick={() => reset.mutate()}
              disabled={reset.isPending}
            >
              <RotateCcw size={14} />
              <span>{reset.isPending ? "Resetting…" : "Reset defaults"}</span>
            </button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
