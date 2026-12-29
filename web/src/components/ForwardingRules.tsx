import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import {
  CheckCircle2,
  FlaskConical,
  Pencil,
  Plus,
  Route,
  Save,
  Trash2,
  X,
  XCircle,
} from "lucide-react";
import { api, LocalDNSConfig, LocalDNSForwardRule, LocalDNSTestResult } from "../api";
import { useToast } from "./Toast";
import Select from "./Select";

type Draft = { id: string; name: string; zones: string; servers: string; enabled: boolean };

const EMPTY: Draft = { id: "", name: "", zones: "", servers: "", enabled: true };

const TEMPLATES: { label: string; draft: Omit<Draft, "id" | "enabled"> }[] = [
  { label: "Corporate VPN", draft: { name: "Corporate VPN", zones: "corp.example.com", servers: "10.10.0.53" } },
  { label: "Homelab subnet", draft: { name: "Homelab", zones: "lab.lan, 192.168.50.0/24", servers: "192.168.50.1" } },
  { label: "Tailscale MagicDNS", draft: { name: "Tailscale", zones: "ts.net, 100.64.0.0/10", servers: "100.100.100.100" } },
  { label: "Active Directory", draft: { name: "Active Directory", zones: "ad.example.com, _msdcs.ad.example.com", servers: "10.0.0.10, 10.0.0.11" } },
];

const splitList = (s: string) =>
  s
    .split(/[,\s]+/)
    .map((x) => x.trim())
    .filter(Boolean);

export default function ForwardingRules({
  config,
  readOnly = false,
  embedded = false,
}: {
  config: LocalDNSConfig | undefined;
  readOnly?: boolean;
  embedded?: boolean;
}) {
  const qc = useQueryClient();
  const toast = useToast();
  const rules = config?.rules ?? [];

  const [draft, setDraft] = useState<Draft | null>(null);
  const [testName, setTestName] = useState("");
  const [testType, setTestType] = useState("A");
  const [testResult, setTestResult] = useState<LocalDNSTestResult | null>(null);

  const save = useMutation({
    mutationFn: (next: LocalDNSForwardRule[]) => {
      if (!config) throw new Error("Configuration is still loading");
      return api.setLocalDNSConfig({ ...config, rules: next });
    },
    onSuccess: (saved) => {
      qc.setQueryData(["local-dns-config"], saved);
      qc.invalidateQueries({ queryKey: ["cache"] });
    },
  });

  const test = useMutation({
    mutationFn: ({ name, type }: { name: string; type: string }) => api.testLocalDNSForward(name, type),
    onSuccess: (res) => setTestResult(res),
    onError: (e: Error) => toast.error(e.message || "Test failed"),
  });

  const submitDraft = (e: React.FormEvent) => {
    e.preventDefault();
    if (!draft) return;
    const rule: LocalDNSForwardRule = {
      id: draft.id,
      name: draft.name.trim(),
      enabled: draft.enabled,
      zones: splitList(draft.zones),
      servers: splitList(draft.servers),
    };
    const next = draft.id ? rules.map((r) => (r.id === draft.id ? rule : r)) : [...rules, rule];
    save.mutate(next, {
      onSuccess: () => {
        toast.success(draft.id ? `Updated rule ${rule.name || rule.zones[0]}` : `Added rule ${rule.name || rule.zones[0]}`);
        setDraft(null);
      },
      onError: (err: Error) => toast.error(err.message || "Failed to save rule"),
    });
  };

  const toggle = (rule: LocalDNSForwardRule) =>
    save.mutate(
      rules.map((r) => (r.id === rule.id ? { ...r, enabled: !r.enabled } : r)),
      {
        onSuccess: () => toast.info(`${rule.name || rule.zones[0]} ${rule.enabled ? "disabled" : "enabled"}`),
        onError: (err: Error) => toast.error(err.message || "Failed to update rule"),
      }
    );

  const remove = (rule: LocalDNSForwardRule) =>
    save.mutate(
      rules.filter((r) => r.id !== rule.id),
      {
        onSuccess: () => toast.info(`Removed rule ${rule.name || rule.zones[0]}`),
        onError: (err: Error) => toast.error(err.message || "Failed to remove rule"),
      }
    );

  const runTest = (name: string, type = testType) => {
    const n = name.trim();
    if (!n) return;
    setTestName(n);
    test.mutate({ name: n, type });
  };

  const testRule = (rule: LocalDNSForwardRule) => {
    const zone = rule.zones[0] ?? "";
    if (zone.includes("/")) {
      // Subnet: test the first host address's reverse PTR lookup.
      const base = zone.split("/")[0];
      const host = base.includes(":") ? base.replace(/::$/, "::1") : base.replace(/\.0$/, ".1");
      setTestType("PTR");
      runTest(host, "PTR");
    } else {
      setTestType("SOA");
      runTest(zone, "SOA");
    }
  };

  const content = (
    <>
      {embedded ? (
        <div className="ldns-subbar">
          <p className="cf-hint">
            Route specific domains (<code>corp.example.com</code>) or subnets (<code>192.168.50.0/24</code>) to
            dedicated DNS servers. Longest match wins, and blocklists still apply.
          </p>
          {!readOnly && !draft && (
            <button
              type="button"
              className="btn btn-primary btn-sm"
              onClick={() => setDraft({ ...EMPTY })}
              disabled={!config}
            >
              <Plus size={14} />
              <span>Add rule</span>
            </button>
          )}
        </div>
      ) : (
        <div className="panel-header">
          <div className="panel-title-group">
            <div className="panel-icon-badge">
              <Route size={18} />
            </div>
            <div>
              <h2>Conditional Forwarding Rules</h2>
              <p className="panel-subtitle">
                Send specific domains or subnets to their own DNS servers, e.g. <code>corp.example.com</code> →
                your VPN DNS, or <code>192.168.50.0/24</code> reverse lookups → your homelab DNS. The most specific
                match wins, and blocklists still apply.
              </p>
            </div>
          </div>
          {!readOnly && !draft && (
            <button type="button" className="btn btn-primary" onClick={() => setDraft({ ...EMPTY })} disabled={!config}>
              <Plus size={14} />
              <span>Add rule</span>
            </button>
          )}
        </div>
      )}

      {draft && !readOnly && (
        <form onSubmit={submitDraft} className="cf-editor">
          {!draft.id && (
            <div className="cf-templates">
              <span className="cf-templates-label">Start from:</span>
              {TEMPLATES.map((t) => (
                <button
                  key={t.label}
                  type="button"
                  className="cf-template-chip"
                  onClick={() => setDraft({ ...draft, ...t.draft })}
                >
                  {t.label}
                </button>
              ))}
            </div>
          )}
          <div className="cf-editor-grid">
            <div className="form-field">
              <label htmlFor="cf-name">Name</label>
              <input
                id="cf-name"
                className="form-input"
                value={draft.name}
                maxLength={80}
                placeholder="Corporate VPN"
                onChange={(e) => setDraft({ ...draft, name: e.target.value })}
              />
            </div>
            <div className="form-field">
              <label htmlFor="cf-zones">Domains or subnets</label>
              <input
                id="cf-zones"
                className="form-input"
                value={draft.zones}
                placeholder="corp.example.com, 10.10.0.0/16"
                onChange={(e) => setDraft({ ...draft, zones: e.target.value })}
              />
            </div>
            <div className="form-field">
              <label htmlFor="cf-servers">DNS servers (tried in order)</label>
              <input
                id="cf-servers"
                className="form-input"
                value={draft.servers}
                placeholder="10.10.0.53, 10.10.0.54:5353"
                onChange={(e) => setDraft({ ...draft, servers: e.target.value })}
              />
            </div>
          </div>
          <p className="cf-hint">
            Subdomains are included automatically. Subnets become reverse PTR zones, so client IPs in that range
            resolve to hostnames from that server. Use IP addresses for servers; hostnames would need the resolver
            you are configuring.
          </p>
          <div className="cf-editor-actions">
            <button type="button" className="btn btn-ghost" onClick={() => setDraft(null)}>
              <X size={14} />
              <span>Cancel</span>
            </button>
            <button
              type="submit"
              className="btn btn-primary"
              disabled={save.isPending || !draft.zones.trim() || !draft.servers.trim()}
            >
              <Save size={14} />
              <span>{save.isPending ? "Saving…" : draft.id ? "Save rule" : "Add rule"}</span>
            </button>
          </div>
        </form>
      )}

      <div className="table-responsive" style={{ marginTop: draft ? 16 : 4 }}>
        <table className="modern-table fixed-table cf-table">
          <thead>
            <tr>
              <th className="col-toggle">On</th>
              <th className="col-fluid-sm">Rule</th>
              <th className="col-fluid-wrap">Domains / Subnets</th>
              <th className="col-fluid-md">DNS Servers</th>
              <th className="col-actions-3 text-right">Actions</th>
            </tr>
          </thead>
          <tbody>
            {rules.length === 0 ? (
              <tr>
                <td colSpan={5} className="local-dns-empty">
                  No forwarding rules yet. Names not covered here use your normal upstream resolvers (and the LAN
                  router upstream below, if set).
                </td>
              </tr>
            ) : (
              rules.map((r) => (
                <tr key={r.id} className={r.enabled ? "" : "cf-row-off"}>
                  <td>
                    <button
                      type="button"
                      role="switch"
                      aria-checked={r.enabled}
                      aria-label={`Enable ${r.name || r.zones[0]}`}
                      disabled={readOnly || save.isPending}
                      className={`switch-toggle ${r.enabled ? "on" : ""}`}
                      onClick={() => toggle(r)}
                    >
                      <span className="switch-thumb" />
                    </button>
                  </td>
                  <td>
                    <strong className="cf-rule-name">{r.name || "Untitled rule"}</strong>
                  </td>
                  <td>
                    <div className="cf-chip-row">
                      {r.zones.map((z) => (
                        <code key={z} className={`cf-chip ${z.includes("/") ? "subnet" : ""}`}>
                          {z}
                        </code>
                      ))}
                    </div>
                  </td>
                  <td>
                    <div className="cf-chip-row">
                      {r.servers.map((s, i) => (
                        <code key={s} className="cf-chip server" title={i === 0 ? "Primary" : `Failover #${i}`}>
                          {s.replace(/:53$/, "")}
                        </code>
                      ))}
                    </div>
                  </td>
                  <td className="text-right">
                    <div className="cf-actions">
                      <button
                        type="button"
                        className="btn-icon-table ghost"
                        title="Test this rule"
                        aria-label={`Test ${r.name || r.zones[0]}`}
                        disabled={test.isPending}
                        onClick={() => testRule(r)}
                      >
                        <FlaskConical size={14} />
                      </button>
                      {!readOnly && (
                        <>
                          <button
                            type="button"
                            className="btn-icon-table ghost"
                            title="Edit rule"
                            aria-label={`Edit ${r.name || r.zones[0]}`}
                            onClick={() =>
                              setDraft({
                                id: r.id,
                                name: r.name ?? "",
                                zones: r.zones.join(", "),
                                servers: r.servers.map((s) => s.replace(/:53$/, "")).join(", "),
                                enabled: r.enabled,
                              })
                            }
                          >
                            <Pencil size={14} />
                          </button>
                          <button
                            type="button"
                            className="btn-icon-table ghost"
                            title="Delete rule"
                            aria-label={`Delete ${r.name || r.zones[0]}`}
                            disabled={save.isPending}
                            onClick={() => remove(r)}
                          >
                            <Trash2 size={14} />
                          </button>
                        </>
                      )}
                    </div>
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>

      <form
        className="cf-test-bar"
        onSubmit={(e) => {
          e.preventDefault();
          runTest(testName);
        }}
      >
        <FlaskConical size={15} className="cf-test-icon" />
        <input
          className="form-input"
          value={testName}
          placeholder="Test a name or IP, e.g. git.corp.example.com or 192.168.50.10"
          aria-label="Name or IP to test"
          onChange={(e) => setTestName(e.target.value)}
        />
        <Select
          className="cf-test-type"
          value={testType}
          ariaLabel="Record type"
          searchable={false}
          onChange={setTestType}
          options={["A", "AAAA", "CNAME", "PTR", "SRV", "TXT", "MX", "SOA"].map((t) => ({
            value: t,
            label: t,
          }))}
        />
        <button type="submit" className="btn btn-ghost" disabled={test.isPending || !testName.trim()}>
          {test.isPending ? "Testing…" : "Test"}
        </button>
      </form>

      {testResult && (
        <div className={`cf-test-result ${testResult.error ? "err" : "ok"}`}>
          {testResult.error ? <XCircle size={15} /> : <CheckCircle2 size={15} />}
          <div className="cf-test-body">
            <div>
              <code>{testResult.name}</code> <span className="cf-muted">{testResult.type}</span>
              {testResult.matched && (
                <>
                  {" "}
                  → rule <strong>{testResult.rule || "—"}</strong>
                  {testResult.zone && <span className="cf-muted"> (zone {testResult.zone})</span>}
                </>
              )}
            </div>
            {testResult.error ? (
              <div className="cf-muted">{testResult.error}</div>
            ) : (
              <>
                <div className="cf-muted">
                  {testResult.rcode} from <code>{testResult.server}</code> in {testResult.latency_ms.toFixed(1)} ms
                </div>
                {(testResult.answers ?? []).length > 0 ? (
                  <div className="cf-chip-row" style={{ marginTop: 4 }}>
                    {testResult.answers!.map((a) => (
                      <code key={a} className="cf-chip">
                        {a}
                      </code>
                    ))}
                  </div>
                ) : (
                  <div className="cf-muted">No answer records (server responded with an empty answer).</div>
                )}
              </>
            )}
          </div>
        </div>
      )}
    </>
  );

  return embedded ? <div className="ldns-section">{content}</div> : <section className="panel">{content}</section>;
}
