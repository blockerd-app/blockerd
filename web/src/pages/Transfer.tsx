import { useEffect, useMemo, useRef, useState } from "react";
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
  FileJson,
  ShieldCheck,
  RefreshCw,
} from "lucide-react";
import { proExt } from "@pro-ext";
import { api, ImportResult, MigrateImportResult } from "../api";
import Modal from "../components/Modal";
import { useToast } from "../components/Toast";

type BackupSectionKey =
  | "lists"
  | "rules"
  | "clients"
  | "apps"
  | "local_dns"
  | "settings"
  | "sso";

interface BackupSectionDef {
  key: BackupSectionKey;
  label: string;
  proOnly?: boolean;
}

const ALL_SECTIONS: BackupSectionDef[] = [
  { key: "lists", label: "Block lists & Categories" },
  { key: "rules", label: "Allow & Deny Rules" },
  { key: "clients", label: "Clients, Groups & Schedules" },
  { key: "apps", label: "Apps & SafeSearch" },
  { key: "local_dns", label: "Local DNS & Forwarding" },
  { key: "settings", label: "Upstreams, Encrypted DNS & Webhooks" },
  { key: "sso", label: "SSO & Portal Access", proOnly: true },
];

interface DetectedSection {
  present: boolean;
  detail: string;
}

interface ParsedBackupMeta {
  serverName?: string;
  exportedAt?: string;
  version?: number;
  sections: Record<BackupSectionKey, DetectedSection>;
}

function plural(n: number, singular: string, pluralWord = `${singular}s`): string {
  return `${n} ${n === 1 ? singular : pluralWord}`;
}

function formatSSOProvider(provider?: string): string {
  const p = (provider || "").toLowerCase();
  if (p === "oidc") return "OIDC";
  if (p === "saml") return "SAML 2.0";
  return "SSO";
}

function inspectBackupDoc(raw: unknown): { meta?: ParsedBackupMeta; error?: string } {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) {
    return { error: "That file does not contain a valid BlockerD backup object." };
  }
  const doc = raw as Record<string, unknown>;
  if (typeof doc.format === "string" && doc.format !== "" && doc.format !== "blocker-export") {
    return { error: "This JSON file is not a BlockerD backup export." };
  }
  if (typeof doc.version === "number" && doc.version > 2) {
    return { error: `Export version ${doc.version} is newer than this server understands.` };
  }

  const arr = (k: string): unknown[] => (Array.isArray(doc[k]) ? (doc[k] as unknown[]) : []);
  const listsArr = arr("lists");
  const catsArr = arr("categories");
  const rulesArr = arr("rules");
  const clientsArr = arr("clients");
  const groupsArr = arr("groups");
  const schedsArr = arr("schedules");
  const svcsArr = arr("services");
  const ssArr = arr("safesearch");

  // Lists & Categories
  const listParts: string[] = [];
  if (listsArr.length > 0) listParts.push(plural(listsArr.length, "list"));
  if (catsArr.length > 0) listParts.push(plural(catsArr.length, "category", "categories"));

  // Clients, Groups & Schedules
  const clientParts: string[] = [];
  if (clientsArr.length > 0) clientParts.push(plural(clientsArr.length, "client"));
  if (groupsArr.length > 0) clientParts.push(plural(groupsArr.length, "group"));
  if (schedsArr.length > 0) clientParts.push(plural(schedsArr.length, "schedule"));

  // Apps & SafeSearch
  const appParts: string[] = [];
  if (svcsArr.length > 0) appParts.push(plural(svcsArr.length, "app block"));
  if (ssArr.length > 0) appParts.push(plural(ssArr.length, "SafeSearch policy", "SafeSearch policies"));

  // Local DNS & Forwarding
  const localParts: string[] = [];
  let hasLocalDns = false;
  if (doc.local_dns && typeof doc.local_dns === "object" && !Array.isArray(doc.local_dns)) {
    const ld = doc.local_dns as Record<string, unknown>;
    const recs = Array.isArray(ld.records) ? ld.records.length : 0;
    const cfg = ld.config && typeof ld.config === "object" ? (ld.config as Record<string, unknown>) : null;
    const fwdRules = cfg && Array.isArray(cfg.rules) ? cfg.rules.length : 0;
    const domains = cfg && Array.isArray(cfg.domains) ? cfg.domains.length : 0;
    const hasUpstream = Boolean(cfg && typeof cfg.upstream === "string" && cfg.upstream.trim());
    if (recs > 0) localParts.push(plural(recs, "record"));
    if (fwdRules > 0) localParts.push(plural(fwdRules, "forwarding rule"));
    if (domains > 0 || hasUpstream) localParts.push("LAN config");
    hasLocalDns = recs > 0 || fwdRules > 0 || domains > 0 || hasUpstream;
  }

  // Server Settings
  const settingParts: string[] = [];
  if (Array.isArray(doc.upstreams) && doc.upstreams.length > 0) settingParts.push("Upstreams");
  if (typeof doc.retain_days === "number" && doc.retain_days > 0) {
    settingParts.push(`${doc.retain_days}d retention`);
  }
  if (doc.encrypted_dns && typeof doc.encrypted_dns === "object") settingParts.push("Encrypted DNS");
  if (Array.isArray(doc.alert_webhooks) && doc.alert_webhooks.length > 0) {
    settingParts.push(plural(doc.alert_webhooks.length, "webhook"));
  }

  // SSO & Portal Access
  let hasSSO = false;
  let ssoDetail = "Not in backup";
  if (doc.sso && typeof doc.sso === "object" && !Array.isArray(doc.sso)) {
    const sso = doc.sso as Record<string, unknown>;
    const provider = typeof sso.provider === "string" ? sso.provider.trim() : "";
    const providerName = typeof sso.provider_name === "string" ? sso.provider_name.trim() : "";
    const enabled = Boolean(sso.enabled);
    hasSSO = true;
    const label = providerName
      ? `${providerName} (${formatSSOProvider(provider)})`
      : formatSSOProvider(provider);
    ssoDetail = `${label} · ${enabled ? "Enabled" : "Disabled"}`;
  }

  const server =
    doc.server && typeof doc.server === "object" ? (doc.server as Record<string, unknown>) : null;
  const serverName =
    server && typeof server.name === "string" && server.name.trim() ? server.name.trim() : undefined;

  let exportedAt: string | undefined;
  if (typeof doc.exported_at === "string" && doc.exported_at.trim()) {
    const d = new Date(doc.exported_at);
    if (!Number.isNaN(d.getTime())) {
      exportedAt = d.toLocaleString(undefined, {
        month: "short",
        day: "numeric",
        year: "numeric",
        hour: "numeric",
        minute: "2-digit",
      });
    }
  }

  return {
    meta: {
      serverName,
      exportedAt,
      version: typeof doc.version === "number" ? doc.version : undefined,
      sections: {
        lists: {
          present: listParts.length > 0,
          detail: listParts.length > 0 ? listParts.join(" · ") : "Not in backup",
        },
        rules: {
          present: rulesArr.length > 0,
          detail: rulesArr.length > 0 ? plural(rulesArr.length, "rule") : "Not in backup",
        },
        clients: {
          present: clientParts.length > 0,
          detail: clientParts.length > 0 ? clientParts.join(" · ") : "Not in backup",
        },
        apps: {
          present: appParts.length > 0,
          detail: appParts.length > 0 ? appParts.join(" · ") : "Not in backup",
        },
        local_dns: {
          present: hasLocalDns,
          detail: localParts.length > 0 ? localParts.join(" · ") : "Not in backup",
        },
        settings: {
          present: settingParts.length > 0,
          detail: settingParts.length > 0 ? settingParts.join(" · ") : "Not in backup",
        },
        sso: {
          present: hasSSO,
          detail: ssoDetail,
        },
      },
    },
  };
}

function buildImportTiles(r: ImportResult, included?: BackupSectionKey[]) {
  const has = (k: BackupSectionKey) => !included || included.includes(k);
  const d = r.dry_run;
  const verb = d ? "to add" : "added";
  const tiles: { key: string; label: string; value: string; sub: string }[] = [];

  if (has("lists")) {
    tiles.push({
      key: "lists",
      label: "Block lists & Categories",
      value: `+${r.lists.added} ${verb}`,
      sub: `${r.lists.existing} already present`,
    });
  }
  if (has("rules")) {
    tiles.push({
      key: "rules",
      label: "Allow & Deny Rules",
      value: `+${r.rules.added} ${verb}`,
      sub: `${r.rules.merged} ${d ? "to widen" : "widened"} · ${r.rules.unchanged} unchanged`,
    });
  }
  if (has("clients") || r.clients.created > 0 || r.clients.matched > 0) {
    const subParts = [`${r.clients.matched} matched`];
    if (r.groups) {
      subParts.push(`+${r.groups.added} groups${r.groups.merged ? ` (${r.groups.merged} merged)` : ""}`);
    }
    if (r.schedules) {
      subParts.push(`+${r.schedules.added} schedules`);
    }
    tiles.push({
      key: "clients",
      label: "Clients, Groups & Schedules",
      value: `+${r.clients.created} ${d ? "to create" : "created"}`,
      sub: subParts.join(" · "),
    });
  }
  if (has("apps") && r.apps) {
    tiles.push({
      key: "apps",
      label: "Apps & SafeSearch",
      value: `+${r.apps.services_added} apps`,
      sub: `+${r.apps.safesearch_added} SafeSearch ${verb}`,
    });
  }
  if (has("local_dns") && r.local_dns) {
    const subParts = [`${r.local_dns.records_existing} existing`];
    if (r.local_dns.rules_added > 0) subParts.push(`+${r.local_dns.rules_added} forwarding rules`);
    if (r.local_dns.config_updated) subParts.push("LAN config updated");
    tiles.push({
      key: "local_dns",
      label: "Local DNS & Forwarding",
      value: `+${r.local_dns.records_added} records`,
      sub: subParts.join(" · "),
    });
  }
  if (has("settings") && r.settings) {
    const notes: string[] = [];
    if (r.settings.upstreams_updated) notes.push("Upstreams");
    if (r.settings.retain_days_updated) notes.push("Log retention");
    if (r.settings.encrypted_dns_updated) notes.push("Encrypted DNS");
    if (r.settings.webhooks_added > 0 || r.settings.webhooks_existing > 0) {
      notes.push(`+${r.settings.webhooks_added} webhooks`);
    }
    if (notes.length > 0) {
      tiles.push({
        key: "settings",
        label: "Server Settings",
        value: d ? "Will update" : "Updated",
        sub: notes.join(" · "),
      });
    }
  }
  if (has("sso") && r.sso) {
    tiles.push({
      key: "sso",
      label: "SSO & Portal Access",
      value: d ? "Will apply" : "Applied",
      sub: `${formatSSOProvider(r.sso.provider)} · ${r.sso.enabled ? "Enabled" : "Disabled"}`,
    });
  }
  return tiles;
}

function ImportSummaryCards({
  r,
  included,
}: {
  r: ImportResult;
  included?: BackupSectionKey[];
}) {
  const skipped = r.lists.invalid.length + r.rules.invalid.length;
  const tiles = buildImportTiles(r, included);

  return (
    <div className="imp-summary-wrap">
      {tiles.length > 0 && (
        <div className="imp-preview-grid">
          {tiles.map((t) => (
            <div key={t.key} className="imp-preview-tile">
              <span className="imp-preview-label">{t.label}</span>
              <span className="imp-preview-value">{t.value}</span>
              <span className="imp-preview-sub">{t.sub}</span>
            </div>
          ))}
        </div>
      )}

      {!!r.warnings?.length && (
        <div className="migrate-warnings" style={{ marginBottom: skipped > 0 ? 12 : 0 }}>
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
        <details className="migrate-skipped" open={skipped <= 6}>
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

  const exportDefs = useMemo(
    () => ALL_SECTIONS.filter((s) => !s.proOnly || proExt.proEnabled),
    [],
  );

  // Export selection state
  const [exportSel, setExportSel] = useState<Record<BackupSectionKey, boolean>>({
    lists: true,
    rules: true,
    clients: true,
    apps: true,
    local_dns: true,
    settings: true,
    sso: proExt.proEnabled,
  });

  // Import backup modal state
  const [text, setText] = useState("");
  const [fileName, setFileName] = useState("");
  const [parsedMeta, setParsedMeta] = useState<ParsedBackupMeta | null>(null);
  const [importModalOpen, setImportModalOpen] = useState(false);
  const [importDragging, setImportDragging] = useState(false);
  const [importSel, setImportSel] = useState<Record<BackupSectionKey, boolean>>({
    lists: false,
    rules: false,
    clients: false,
    apps: false,
    local_dns: false,
    settings: false,
    sso: false,
  });
  const [preview, setPreview] = useState<ImportResult | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);
  const [previewError, setPreviewError] = useState("");
  const [applied, setApplied] = useState<{
    result: ImportResult;
    sections: BackupSectionKey[];
    fileName: string;
  } | null>(null);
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
      "sso-config",
      "summary",
    ]) {
      qc.invalidateQueries({ queryKey: [k] });
    }
  };

  const selectedExportSections = exportDefs
    .filter((s) => exportSel[s.key])
    .map((s) => s.key);

  const visibleImportDefs = useMemo(
    () =>
      ALL_SECTIONS.filter(
        (s) => !s.proOnly || proExt.proEnabled || Boolean(parsedMeta?.sections[s.key]?.present),
      ),
    [parsedMeta],
  );

  const availableImportSections = useMemo(
    () =>
      visibleImportDefs
        .filter((s) => Boolean(parsedMeta?.sections[s.key]?.present))
        .map((s) => s.key),
    [visibleImportDefs, parsedMeta],
  );

  const selectedImportSections = useMemo(
    () => availableImportSections.filter((k) => importSel[k]),
    [availableImportSections, importSel],
  );

  const selectedImportKey = selectedImportSections.join(",");

  // Automatically refresh dry-run preview whenever the selected import sections change
  useEffect(() => {
    if (!importModalOpen || !text) return;
    if (selectedImportSections.length === 0) {
      setPreview(null);
      setPreviewError("");
      setPreviewLoading(false);
      return;
    }
    let cancelled = false;
    setPreviewLoading(true);
    setPreviewError("");
    api
      .importDoc(text, true, selectedImportSections)
      .then((res) => {
        if (!cancelled) {
          setPreview(res);
          setPreviewLoading(false);
        }
      })
      .catch((err: Error) => {
        if (!cancelled) {
          setPreview(null);
          setPreviewError(err.message || "Failed to preview backup");
          setPreviewLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [importModalOpen, text, selectedImportKey]);

  const download = useMutation({
    mutationFn: () => {
      if (selectedExportSections.length === 0) {
        return Promise.reject(new Error("Select at least one section to export"));
      }
      return api.exportFile(selectedExportSections);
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

  const apply = useMutation({
    mutationFn: () => {
      if (selectedImportSections.length === 0) {
        return Promise.reject(new Error("Select at least one section to import"));
      }
      return api.importDoc(text, false, selectedImportSections);
    },
    onSuccess: (r) => {
      const importedFile = fileName;
      const importedSections = [...selectedImportSections];
      setApplied({ result: r, sections: importedSections, fileName: importedFile });
      setImportModalOpen(false);
      setPreview(null);
      setText("");
      setFileName("");
      setParsedMeta(null);
      if (fileRef.current) fileRef.current.value = "";
      invalidateAll();
      toast.success(
        `Backup imported (${importedSections.length} ${importedSections.length === 1 ? "section" : "sections"})`,
      );
    },
    onError: (e: Error) => {
      toast.error(e.message || "Backup import failed");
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

  const resetImportModal = () => {
    setImportModalOpen(false);
    setPreview(null);
    setPreviewError("");
    setPreviewLoading(false);
    setText("");
    setFileName("");
    setParsedMeta(null);
    apply.reset();
    if (fileRef.current) fileRef.current.value = "";
  };

  const choose = async (f?: File) => {
    setProblem("");
    apply.reset();
    if (!f) return;
    const t = await f.text();
    let parsed: unknown;
    try {
      parsed = JSON.parse(t);
    } catch {
      setProblem("That file is not valid JSON.");
      if (fileRef.current) fileRef.current.value = "";
      return;
    }
    const { meta, error } = inspectBackupDoc(parsed);
    if (error || !meta) {
      setProblem(error || "Invalid BlockerD backup file.");
      if (fileRef.current) fileRef.current.value = "";
      return;
    }

    const nextSel: Record<BackupSectionKey, boolean> = {
      lists: meta.sections.lists.present,
      rules: meta.sections.rules.present,
      clients: meta.sections.clients.present,
      apps: meta.sections.apps.present,
      local_dns: meta.sections.local_dns.present,
      settings: meta.sections.settings.present,
      sso: meta.sections.sso.present,
    };

    setText(t);
    setFileName(f.name);
    setParsedMeta(meta);
    setImportSel(nextSel);
    setPreview(null);
    setPreviewError("");
    setImportModalOpen(true);
    if (fileRef.current) fileRef.current.value = "";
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

  const setAllImportSections = (checked: boolean) => {
    setImportSel((prev) => {
      const next = { ...prev };
      for (const k of availableImportSections) {
        next[k] = checked;
      }
      return next;
    });
  };

  const modalSubtitle = [
    fileName,
    parsedMeta?.serverName ? `From ${parsedMeta.serverName}` : "",
    parsedMeta?.exportedAt || "",
  ]
    .filter(Boolean)
    .join(" · ");

  const exportError = download.error as Error | null;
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
        Export a portable JSON backup of your blocklists, rules, clients, groups, schedules, app
        blocks, SafeSearch, Local DNS &amp; forwarding rules, server settings
        {proExt.proEnabled ? ", and SSO configuration" : ""}. Secrets (API tokens, TLS private
        keys, webhook tokens, OIDC client secrets, license keys) and query logs are never exported.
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
                  <p className="panel-subtitle">
                    Click to download selected configuration ({selectedExportSections.length} of{" "}
                    {exportDefs.length} sections)
                  </p>
                </div>
              </div>
            </div>
          </div>
        </div>

        <div className="bar" style={{ marginTop: "16px", flexWrap: "wrap" }}>
          {exportDefs.map((sec) => (
            <label key={sec.key} className="checkbox-chip">
              <input
                type="checkbox"
                checked={exportSel[sec.key]}
                onChange={(e) =>
                  setExportSel((prev) => ({ ...prev, [sec.key]: e.target.checked }))
                }
              />{" "}
              {sec.label}
            </label>
          ))}
        </div>
        {exportError && (
          <p className="error" style={{ marginTop: 12 }}>
            {exportError.message}
          </p>
        )}
      </section>

      {/* Import BlockerD Backup */}
      <section className="panel">
        <div className="panel-header">
          <div className="panel-title-group">
            <div className="panel-icon-badge">
              <Upload size={18} />
            </div>
            <div>
              <h2>Import Backup</h2>
              <p className="panel-subtitle">
                Choose which sections to restore from a BlockerD JSON backup with live preview
              </p>
            </div>
          </div>
        </div>

        <div
          className={`migrate-dropzone ${importDragging ? "dragging" : ""}`}
          onDragOver={(e) => {
            e.preventDefault();
            setImportDragging(true);
          }}
          onDragLeave={() => setImportDragging(false)}
          onDrop={(e) => {
            e.preventDefault();
            setImportDragging(false);
            choose(e.dataTransfer.files?.[0]);
          }}
          onClick={() => fileRef.current?.click()}
          role="button"
          tabIndex={0}
          onKeyDown={(e) => {
            if (e.key === "Enter" || e.key === " ") {
              e.preventDefault();
              fileRef.current?.click();
            }
          }}
        >
          <FileJson size={22} className="migrate-dropzone-icon" />
          <div className="migrate-dropzone-text">
            <strong>Drop a BlockerD JSON backup file here</strong>
            <span>
              or click to browse — select sections and review a dry-run preview before applying
            </span>
          </div>
          <input
            ref={fileRef}
            type="file"
            accept=".json,application/json"
            aria-label="BlockerD backup JSON file to import"
            onChange={(e) => choose(e.target.files?.[0])}
            style={{ display: "none" }}
          />
        </div>

        <p className="hint" style={{ marginTop: "14px", marginBottom: 0 }}>
          Importing merges safely: nothing is removed or disabled. Lists and rules you already have
          stay as they are; existing rules are only widened.
        </p>

        {problem && (
          <p className="error" style={{ marginTop: 12 }}>
            {problem}
          </p>
        )}

        {applied && (
          <div className="migrate-preview-box">
            <div className="imp-applied-header">
              <div className="migrate-source-badge">
                <CheckCircle2 size={13} />
                <span>
                  Imported {applied.fileName} ({applied.sections.length}{" "}
                  {applied.sections.length === 1 ? "section" : "sections"})
                </span>
              </div>
              <button
                type="button"
                className="imp-text-btn"
                onClick={() => setApplied(null)}
                aria-label="Dismiss import summary"
              >
                Dismiss
              </button>
            </div>
            <p className="hint" style={{ marginBottom: 12 }}>
              New blocklists sync in the background and restored settings take effect immediately.
            </p>
            <ImportSummaryCards r={applied.result} included={applied.sections} />
          </div>
        )}
      </section>

      {/* Selective Import Backup Modal */}
      <Modal
        isOpen={importModalOpen}
        onClose={resetImportModal}
        title="Import Backup"
        subtitle={modalSubtitle}
        maxWidth="680px"
        maxHeight="86vh"
        bodyClassName="modal-body-import"
        headerActions={
          <button
            type="button"
            className="btn btn-secondary btn-sm"
            onClick={() => fileRef.current?.click()}
            disabled={apply.isPending}
          >
            <Upload size={13} />
            <span>Change file</span>
          </button>
        }
      >
        <div className="imp-modal-layout">
          <div className="imp-modal-scroll">
            {/* Step 1: Select sections */}
            <div className="imp-modal-section">
              <div className="imp-section-head">
                <div>
                  <span className="imp-section-title">Select sections to import</span>
                  <span className="imp-section-count">
                    {selectedImportSections.length} of {availableImportSections.length} available
                  </span>
                </div>
                {availableImportSections.length > 0 && (
                  <div className="imp-quick-actions">
                    <button
                      type="button"
                      className="imp-text-btn"
                      onClick={() => setAllImportSections(true)}
                      disabled={selectedImportSections.length === availableImportSections.length}
                    >
                      Select all
                    </button>
                    <span className="imp-dot-sep">·</span>
                    <button
                      type="button"
                      className="imp-text-btn"
                      onClick={() => setAllImportSections(false)}
                      disabled={selectedImportSections.length === 0}
                    >
                      None
                    </button>
                  </div>
                )}
              </div>

              {availableImportSections.length === 0 ? (
                <div className="imp-empty-state">
                  This backup file does not contain any importable configuration sections.
                </div>
              ) : (
                <div className="imp-section-grid">
                  {visibleImportDefs.map((sec) => {
                    const info = parsedMeta?.sections[sec.key] ?? {
                      present: false,
                      detail: "Not in backup",
                    };
                    const checked = info.present && Boolean(importSel[sec.key]);
                    return (
                      <label
                        key={sec.key}
                        className={`imp-section-card${checked ? " is-selected" : ""}${
                          !info.present ? " is-unavailable" : ""
                        }`}
                      >
                        <input
                          type="checkbox"
                          checked={checked}
                          disabled={!info.present || apply.isPending}
                          onChange={(e) =>
                            setImportSel((prev) => ({ ...prev, [sec.key]: e.target.checked }))
                          }
                        />
                        <div className="imp-section-card-body">
                          <span className="imp-section-card-title">{sec.label}</span>
                          <span className="imp-section-card-detail">{info.detail}</span>
                        </div>
                      </label>
                    );
                  })}
                </div>
              )}
            </div>

            {/* Step 2: Live dry-run preview */}
            {availableImportSections.length > 0 && (
              <div className="imp-modal-section">
                <div className="imp-section-head">
                  <span className="imp-section-title">Dry-run preview</span>
                  <span className="imp-preview-badge">
                    {previewLoading ? (
                      <>
                        <RefreshCw size={11} className="spin" />
                        <span>Updating…</span>
                      </>
                    ) : (
                      <span>Nothing changed yet</span>
                    )}
                  </span>
                </div>

                {selectedImportSections.length === 0 ? (
                  <div className="imp-empty-state">
                    Select at least one section above to preview and apply changes.
                  </div>
                ) : previewError ? (
                  <p className="error" style={{ margin: 0 }}>
                    {previewError}
                  </p>
                ) : preview ? (
                  <div className={previewLoading ? "imp-preview-dim" : ""}>
                    <ImportSummaryCards r={preview} included={selectedImportSections} />
                  </div>
                ) : (
                  <div className="imp-empty-state">Analyzing selected sections…</div>
                )}
              </div>
            )}

            {apply.error && (
              <p className="error" style={{ margin: 0 }}>
                {(apply.error as Error).message}
              </p>
            )}
          </div>

          <div className="imp-modal-footer">
            <span className="imp-merge-note">
              <ShieldCheck size={14} />
              <span>Merges safely — nothing is removed or disabled</span>
            </span>
            <div className="imp-modal-actions">
              <button
                type="button"
                className="btn btn-secondary"
                onClick={resetImportModal}
                disabled={apply.isPending}
              >
                Cancel
              </button>
              <button
                type="button"
                className="btn btn-primary"
                onClick={() => apply.mutate()}
                disabled={
                  apply.isPending ||
                  previewLoading ||
                  Boolean(previewError) ||
                  selectedImportSections.length === 0
                }
              >
                <Plus size={15} />
                <span>
                  {apply.isPending
                    ? "Importing…"
                    : `Apply Import (${selectedImportSections.length})`}
                </span>
              </button>
            </div>
          </div>
        </div>
      </Modal>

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
