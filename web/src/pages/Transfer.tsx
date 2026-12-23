import { useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { CloudSync, Download, Upload, Plus, X, ArrowDownToLine } from "lucide-react";
import { api, ImportResult } from "../api";

function Summary({ r }: { r: ImportResult }) {
  const d = r.dry_run;
  const skipped = r.lists.invalid.length + r.rules.invalid.length;
  return (
    <div className="hint">
      <ul style={{ paddingLeft: "20px", marginBottom: "20px", lineHeight: "1.6" }}>
        <li>
          Block lists: {r.lists.added} {d ? "to add" : "added"}, {r.lists.existing} already here
          (left as they are)
        </li>
        <li>
          Rules: {r.rules.added} {d ? "to add" : "added"}, {r.rules.merged}{" "}
          {d ? "to widen" : "widened"}, {r.rules.unchanged} unchanged
        </li>
        <li>
          Clients: {r.clients.matched} matched, {r.clients.created} {d ? "to create" : "created"}
        </li>
      </ul>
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

// Export block list sources and rules to a file, or merge such a file into this server.
export default function Transfer() {
  const qc = useQueryClient();
  const fileRef = useRef<HTMLInputElement>(null);
  const [lists, setLists] = useState(true);
  const [rules, setRules] = useState(true);
  const [text, setText] = useState("");
  const [fileName, setFileName] = useState("");
  const [preview, setPreview] = useState<ImportResult | null>(null);
  const [applied, setApplied] = useState<ImportResult | null>(null);
  const [problem, setProblem] = useState("");

  const download = useMutation({
    mutationFn: () =>
      api.exportFile([lists && "lists", rules && "rules"].filter(Boolean) as string[]),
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
      for (const k of ["lists", "rules", "clients", "categories"]) qc.invalidateQueries({ queryKey: [k] });
    },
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
  const error = (download.error || check.error || apply.error) as Error | null;

  return (
    <section className="panel">
      <div className="panel-header">
        <div className="panel-title-group">
          <div className="panel-icon-badge">
            <CloudSync size={18} />
          </div>
          <div>
            <h2>Backup and restore</h2>
            <p className="panel-subtitle">Export and import rules</p>
          </div>
        </div>
      </div>
      <div className="hint" style={{ marginBottom: 13 }}>
        The export holds block list sources, rules and the clients that client-limited rules refer
        to. It never holds tokens or the query log, and the domains inside lists are downloaded
        again by whichever server imports it.
      </div>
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
                  <p className="panel-subtitle">Click to download configuration</p>
                </div>
              </div>
            </div>
          </div>
        </div>

        <div className="bar" style={{ marginTop: "16px" }}>
          <label className="checkbox-chip">
            <input type="checkbox" checked={lists} onChange={(e) => setLists(e.target.checked)} />{" "}
            Block lists
          </label>
          <label className="checkbox-chip">
            <input type="checkbox" checked={rules} onChange={(e) => setRules(e.target.checked)} />{" "}
            Rules
          </label>
        </div>
      </section>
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
                  <p className="panel-subtitle">Click to choose a JSON file to upload</p>
                </div>
              </div>
            </div>
          </div>

          {/* Invisible file input covering ONLY the header */}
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
                className="btn btn-secondary"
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
    </section>
  );
}
