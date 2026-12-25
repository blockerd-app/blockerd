import { useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import {
  CloudSync,
  Download,
  Upload,
  Plus,
  X,
  ArrowRightLeft,
  CheckCircle2,
  AlertTriangle,
  FileArchive,
} from "lucide-react";
import { api, ImportResult, MigrateImportResult } from "../api";
import { useToast } from "../components/Toast";

function Summary({ r }: { r: ImportResult }) {
  const d = r.dry_run;
  const skipped = r.lists.invalid.length + r.rules.invalid.length;
  const verb = d ? "to add" : "added";
  const settingsNotes: string[] = [];
  if (r.settings?.upstreams_updated) settingsNotes.push("Upstream DNS");
  if (r.settings?.retain_days_updated) settingsNotes.push("Log retention");
  if (r.settings?.encrypted_dns_updated) settingsNotes.push("Encrypted DNS & PQ TLS");
  if (r.settings && (r.settings.webhooks_added > 0 || r.settings.webhooks_existing > 0)) {
    settingsNotes.push(
      `${r.settings.webhooks_added} webhook${r.settings.webhooks_added === 1 ? "" : "s"} ${verb}` +
        (r.settings.webhooks_existing > 0 ? ` (${r.settings.webhooks_existing} existing)` : ""),
    );
  }
  return (
    <div className="hint">
      <ul style={{ paddingLeft: "20px", marginBottom: "16px", lineHeight: "1.65" }}>
        <li>
          <strong>Block lists &amp; Categories:</strong> {r.lists.added} {verb}, {r.lists.existing} already present
        </li>
        <li>
          <strong>Allow &amp; Deny Rules:</strong> {r.rules.added} {verb}, {r.rules.merged}{" "}
          {d ? "to widen" : "widened"}, {r.rules.unchanged} unchanged
        </li>
        <li>
          <strong>Clients:</strong> {r.clients.matched} matched, {r.clients.created} {d ? "to create" : "created"}
        </li>
        {r.groups && (
          <li>
            <strong>Client Groups:</strong> {r.groups.added} {verb}, {r.groups.merged} {d ? "to merge" : "merged"}
          </li>
        )}
        {r.schedules && (
          <li>
            <strong>Schedules:</strong> {r.schedules.added} {verb}, {r.schedules.existing} already present
          </li>
        )}
        {r.apps && (
          <li>
            <strong>Apps &amp; SafeSearch:</strong> {r.apps.services_added} app blocks, {r.apps.safesearch_added} SafeSearch policies {verb}
          </li>
        )}
        {r.local_dns && (
          <li>
            <strong>Local DNS &amp; Forwarding:</strong> {r.local_dns.records_added} records {verb} ({r.local_dns.records_existing} existing), {r.local_dns.rules_added} forwarding rules {verb}
            {r.local_dns.config_updated ? " · LAN config updated" : ""}
          </li>
        )}
        {settingsNotes.length > 0 && (
          <li>
            <strong>Server Settings:</strong> {settingsNotes.join(" · ")}
          </li>
        )}
      </ul>
      {!!r.warnings?.length && (
        <div className="migrate-warnings" style={{ marginBottom: 14 }}>
          <div className="migrate-warnings-head">
            <AlertTriangle size={14} />
            <span>Import notes</span>
          </div>
          <ul>
            {r.warnings.map((w, i) => (
              <li key={i}>{w}</li>
            ))}
          </ul>
        </div>
      )}
      {skipped > 0 && (
        <details open>
          <summary className="error">
            {skipped} {skipped === 1 ? "entry" : "entries"} skipped
          </summary>
          <ul>
            {r.lists.invalid.map((u) => (
              <li key={u}>
                List <code>{u}</code>: not an http(s) address
              </li>
            ))}
            {r.rules.invalid.map((x, i) => (
              <li key={i}>
                <code>{x.domain}</code>: {x.error}
              </li>
            ))}
          </ul>
        </details>
      )}
    </div>
  );
}

function MigrateSummary({ r }: { r: MigrateImportResult }) {
  const d = r.dry_run;
  const skipped =
    r.lists.invalid.length + r.rules.invalid.length + r.local_records.invalid.length;

  return (
    <div className="migrate-summary">
      <div className="migrate-source-row">
        <span className="migrate-source-badge">
          <CheckCircle2 size={13} />
          <span>Detected: {r.source_label}</span>
        </span>
      </div>

      <div className="migrate-kpi-grid">
        <div className="migrate-kpi-tile">
          <span className="migrate-kpi-label">Blocklists</span>
          <span className="migrate-kpi-value">
            +{r.lists.added} {d ? "to add" : "added"}
          </span>
          <span className="migrate-kpi-sub">{r.lists.existing} already present</span>
        </div>
        <div className="migrate-kpi-tile">
          <span className="migrate-kpi-label">Allow &amp; Deny Rules</span>
          <span className="migrate-kpi-value">
            +{r.rules.added} {d ? "to add" : "added"}
          </span>
          <span className="migrate-kpi-sub">
            {r.rules.merged} widened · {r.rules.unchanged} unchanged
          </span>
        </div>
        <div className="migrate-kpi-tile">
          <span className="migrate-kpi-label">Local DNS Records</span>
          <span className="migrate-kpi-value">
            +{r.local_records.added} {d ? "to add" : "added"}
          </span>
          <span className="migrate-kpi-sub">{r.local_records.existing} already present</span>
        </div>
        <div className="migrate-kpi-tile">
          <span className="migrate-kpi-label">Clients</span>
          <span className="migrate-kpi-value">
            +{r.clients.created} {d ? "to create" : "created"}
          </span>
          <span className="migrate-kpi-sub">{r.clients.matched} matched existing</span>
        </div>
      </div>

      {r.warnings.length > 0 && (
        <div className="migrate-warnings">
          <div className="migrate-warnings-head">
            <AlertTriangle size={14} />
            <span>Migration notes</span>
          </div>
          <ul>
            {r.warnings.map((w, i) => (
              <li key={i}>{w}</li>
            ))}
          </ul>
        </div>
      )}

      {skipped > 0 && (
        <details className="migrate-skipped" open={skipped <= 6}>
          <summary className="error">
            {skipped} invalid or conflicting {skipped === 1 ? "entry" : "entries"} skipped
          </summary>
          <ul>
            {r.lists.invalid.map((u) => (
              <li key={u}>
                List <code>{u}</code>: not an http(s) URL
              </li>
            ))}
            {r.rules.invalid.map((x, i) => (
              <li key={`r-${i}`}>
                Rule <code>{x.domain}</code>: {x.error}
              </li>
            ))}
            {r.local_records.invalid.map((x, i) => (
              <li key={`l-${i}`}>
                Local DNS <code>{x.domain}</code>: {x.error}
              </li>
            ))}
          </ul>
        </details>
      )}
    </div>
  );
}

// Export block list sources and rules to a file, merge BlockerD backups,
// or migrate from Pi-hole (v5/v6) and AdGuard Home.
export default function Transfer() {
  const qc = useQueryClient();
  const toast = useToast();
  const fileRef = useRef<HTMLInputElement>(null);
  const migrateRef = useRef<HTMLInputElement>(null);

  const [lists, setLists] = useState(true);
  const [rules, setRules] = useState(true);
  const [clients, setClients] = useState(true);
  const [apps, setApps] = useState(true);
  const [localDns, setLocalDns] = useState(true);
  const [settings, setSettings] = useState(true);
  const [text, setText] = useState("");
  const [fileName, setFileName] = useState("");
  const [preview, setPreview] = useState<ImportResult | null>(null);
  const [applied, setApplied] = useState<ImportResult | null>(null);
  const [problem, setProblem] = useState("");

  // Pi-hole / AdGuard Home migration state
  const [migFile, setMigFile] = useState<File | null>(null);
  const [migPreview, setMigPreview] = useState<MigrateImportResult | null>(null);
  const [migApplied, setMigApplied] = useState<MigrateImportResult | null>(null);
  const [migDragging, setMigDragging] = useState(false);

  const invalidateAll = () => {
    for (const k of [
      "lists",
      "rules",
      "clients",
      "categories",
      "groups",
      "schedules",
      "services",
      "safesearch",
      "local-dns-records",
      "local-dns-config",
      "upstreams",
      "encrypted-dns",
      "alerts",
      "summary",
    ]) {
      qc.invalidateQueries({ queryKey: [k] });
    }
  };

  const selectedSections = [
    lists && "lists",
    rules && "rules",
    clients && "clients",
    apps && "apps",
    localDns && "local_dns",
    settings && "settings",
  ].filter(Boolean) as string[];

  const download = useMutation({
    mutationFn: () => {
      if (selectedSections.length === 0) {
        return Promise.reject(new Error("Select at least one section to export"));
      }
      return api.exportFile(selectedSections);
    },
    onSuccess: ({ blob, name }) => {
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = name;
      a.click();
      URL.revokeObjectURL(url);
    },
  });
  const check = useMutation({
    mutationFn: (t: string) => api.importDoc(t, true),
    onSuccess: (r) => setPreview(r),
  });
  const apply = useMutation({
    mutationFn: () => api.importDoc(text, false),
    onSuccess: (r) => {
      setApplied(r);
      setPreview(null);
      invalidateAll();
      toast.success("Backup imported");
    },
  });

  const checkMig = useMutation({
    mutationFn: (f: File) => api.importMigrate(f, true),
    onSuccess: (r) => setMigPreview(r),
  });
  const applyMig = useMutation({
    mutationFn: () => {
      if (!migFile) return Promise.reject(new Error("No file selected"));
      return api.importMigrate(migFile, false);
    },
    onSuccess: (r) => {
      setMigApplied(r);
      setMigPreview(null);
      setMigFile(null);
      if (migrateRef.current) migrateRef.current.value = "";
      invalidateAll();
      toast.success(
        `Imported from ${r.source_label}: +${r.lists.added} lists, +${r.rules.added} rules, +${r.local_records.added} local DNS records`,
      );
    },
    onError: (e: Error) => toast.error(e.message || "Migration import failed"),
  });

  const choose = async (f?: File) => {
    setProblem("");
    setPreview(null);
    setApplied(null);
    setText("");
    setFileName("");
    if (!f) return;
    const t = await f.text();
    try {
      JSON.parse(t);
    } catch {
      setProblem("That file is not valid JSON.");
      return;
    }
    setText(t);
    setFileName(f.name);
    check.mutate(t);
  };

  const chooseMigrate = (f?: File) => {
    setMigPreview(null);
    setMigApplied(null);
    setMigFile(null);
    checkMig.reset();
    applyMig.reset();
    if (!f) return;
    setMigFile(f);
    checkMig.mutate(f);
  };

  const error = (download.error || check.error || apply.error) as Error | null;
  const migError = (checkMig.error || applyMig.error) as Error | null;

  return (
    <section className="panel">
      <div className="panel-header">
        <div className="panel-title-group">
          <div className="panel-icon-badge">
            <CloudSync size={18} />
          </div>
          <div>
            <h2>Backup and restore</h2>
            <p className="panel-subtitle">
              Export BlockerD backups or migrate from Pi-hole and AdGuard Home
            </p>
          </div>
        </div>
      </div>
      <div className="hint" style={{ marginBottom: "var(--panel-gap)" }}>
        Export a portable JSON backup of your blocklists, rules, clients, groups, schedules, app blocks,
        SafeSearch, Local DNS &amp; forwarding rules, and server settings. Secrets (API tokens, TLS private keys,
        webhook tokens, license keys) and query logs are never exported.
      </div>

      {/* Export BlockerD Backup */}
      <section className="panel">
        <div className="import-wrapper" style={{ position: "relative", display: "block" }}>
          <div className="panel-header">
            <div className="panel-header-interactive" onClick={() => download.mutate()}>
              <div className="panel-title-group">
                <div className="panel-icon-badge">
                  <Download size={18} />
                </div>
                <div>
                  <h2>Export Backup</h2>
                  <p className="panel-subtitle">Click to download selected configuration ({selectedSections.length} of 6 sections)</p>
                </div>
              </div>
            </div>
          </div>
        </div>

        <div className="bar" style={{ marginTop: "16px", flexWrap: "wrap" }}>
          <label className="checkbox-chip">
            <input type="checkbox" checked={lists} onChange={(e) => setLists(e.target.checked)} />{" "}
            Block lists &amp; Categories
          </label>
          <label className="checkbox-chip">
            <input type="checkbox" checked={rules} onChange={(e) => setRules(e.target.checked)} />{" "}
            Allow &amp; Deny Rules
          </label>
          <label className="checkbox-chip">
            <input type="checkbox" checked={clients} onChange={(e) => setClients(e.target.checked)} />{" "}
            Clients, Groups &amp; Schedules
          </label>
          <label className="checkbox-chip">
            <input type="checkbox" checked={apps} onChange={(e) => setApps(e.target.checked)} />{" "}
            Apps &amp; SafeSearch
          </label>
          <label className="checkbox-chip">
            <input type="checkbox" checked={localDns} onChange={(e) => setLocalDns(e.target.checked)} />{" "}
            Local DNS &amp; Forwarding
          </label>
          <label className="checkbox-chip">
            <input type="checkbox" checked={settings} onChange={(e) => setSettings(e.target.checked)} />{" "}
            Upstreams, Encrypted DNS &amp; Webhooks
          </label>
        </div>
      </section>

      {/* Import BlockerD Backup */}
      <section className="panel">
        <div className="import-wrapper" style={{ position: "relative", display: "block" }}>
          <div className="panel-header" style={{ marginBottom: 0 }}>
            <div className="panel-header-interactive">
              <div className="panel-title-group">
                <div className="panel-icon-badge">
                  <Upload size={18} />
                </div>
                <div>
                  <h2>Import Backup</h2>
                  <p className="panel-subtitle">Click to choose a BlockerD JSON file to upload</p>
                </div>
              </div>
            </div>
          </div>

          <input
            ref={fileRef}
            type="file"
            accept=".json,application/json"
            aria-label="Export file to import"
            onChange={(e) => choose(e.target.files?.[0])}
            style={{
              position: "absolute",
              top: 0,
              left: 0,
              width: "100%",
              height: "100%",
              opacity: 0,
              cursor: "pointer",
              zIndex: 10,
            }}
          />
        </div>
        <p className="hint" style={{ marginTop: "16px" }}>
          Importing merges: nothing is removed or disabled. Lists and rules you already have stay as
          they are; existing rules are only widened.
        </p>
        {problem && <p className="error">{problem}</p>}
        {error && <p className="error">{error.message}</p>}
        {preview && (
          <div style={{ marginTop: "24px" }}>
            <p className="hint" style={{ fontWeight: 600, marginBottom: "8px" }}>
              <strong>Preview of {fileName}</strong> (nothing has been changed yet)
            </p>
            <Summary r={preview} />
            <div className="bar" style={{ display: "flex", gap: "12px", marginTop: "16px" }}>
              <button
                className="btn btn-primary"
                onClick={() => apply.mutate()}
                disabled={apply.isPending}
              >
                <Plus size={16} />
                Apply import
              </button>
              <button
                className="btn btn-danger-outline"
                onClick={() => {
                  setPreview(null);
                  setText("");
                  setFileName("");
                  if (fileRef.current) fileRef.current.value = "";
                }}
              >
                <X size={16} />
                Cancel
              </button>
            </div>
          </div>
        )}
        {applied && (
          <>
            <p className="hint">
              <strong>Import done.</strong> New block lists download in the background.
            </p>
            <Summary r={applied} />
          </>
        )}
      </section>

      {/* Migrate from Pi-hole / AdGuard Home */}
      <section className="panel">
        <div className="panel-header">
          <div className="panel-title-group">
            <div className="panel-icon-badge">
              <ArrowRightLeft size={18} />
            </div>
            <div>
              <h2>Migrate from Pi-hole or AdGuard Home</h2>
              <p className="panel-subtitle">
                1-click import of blocklists, allow/deny rules, Local DNS records, and named clients
              </p>
            </div>
          </div>
        </div>

        <div className="migrate-format-pills">
          <span className="migrate-format-pill">Pi-hole v5 Teleporter (.tar.gz)</span>
          <span className="migrate-format-pill">Pi-hole v6 Teleporter (.zip / pihole.toml)</span>
          <span className="migrate-format-pill">AdGuard Home (AdGuardHome.yaml)</span>
          <span className="migrate-format-pill">custom.list</span>
        </div>

        <div
          className={`migrate-dropzone ${migDragging ? "dragging" : ""}`}
          onDragOver={(e) => {
            e.preventDefault();
            setMigDragging(true);
          }}
          onDragLeave={() => setMigDragging(false)}
          onDrop={(e) => {
            e.preventDefault();
            setMigDragging(false);
            chooseMigrate(e.dataTransfer.files?.[0]);
          }}
          onClick={() => migrateRef.current?.click()}
          role="button"
          tabIndex={0}
          onKeyDown={(e) => {
            if (e.key === "Enter" || e.key === " ") {
              e.preventDefault();
              migrateRef.current?.click();
            }
          }}
        >
          <FileArchive size={22} className="migrate-dropzone-icon" />
          <div className="migrate-dropzone-text">
            <strong>
              {checkMig.isPending
                ? `Analyzing ${migFile?.name ?? "file"}…`
                : migFile
                  ? migFile.name
                  : "Drop a Pi-hole Teleporter archive or AdGuardHome.yaml here"}
            </strong>
            <span>or click to browse — dry-run preview runs automatically before anything changes</span>
          </div>
          <input
            ref={migrateRef}
            type="file"
            accept=".gz,.tgz,.tar,.zip,.yaml,.yml,.toml,.list,.txt"
            aria-label="Pi-hole or AdGuard Home configuration file"
            onChange={(e) => chooseMigrate(e.target.files?.[0])}
            style={{ display: "none" }}
          />
        </div>

        {migError && (
          <p className="error" style={{ marginTop: 12 }}>
            {migError.message}
          </p>
        )}

        {migPreview && (
          <div className="migrate-preview-box">
            <p className="hint" style={{ fontWeight: 600, marginBottom: 10 }}>
              <strong>Dry-run preview of {migFile?.name}</strong> (nothing has been changed yet)
            </p>
            <MigrateSummary r={migPreview} />
            <div className="bar" style={{ display: "flex", gap: "12px", marginTop: "16px" }}>
              <button
                type="button"
                className="btn btn-primary"
                onClick={() => applyMig.mutate()}
                disabled={applyMig.isPending}
              >
                <Plus size={15} />
                <span>{applyMig.isPending ? "Importing…" : "Apply Migration"}</span>
              </button>
              <button
                type="button"
                className="btn btn-danger-outline"
                onClick={() => {
                  setMigPreview(null);
                  setMigFile(null);
                  if (migrateRef.current) migrateRef.current.value = "";
                }}
              >
                <X size={15} />
                <span>Cancel</span>
              </button>
            </div>
          </div>
        )}

        {migApplied && (
          <div className="migrate-preview-box">
            <p className="hint" style={{ marginBottom: 10 }}>
              <strong>Migration complete!</strong> Imported blocklists are syncing in the background
              and Local DNS records are active immediately.
            </p>
            <MigrateSummary r={migApplied} />
          </div>
        )}
      </section>
    </section>
  );
}
