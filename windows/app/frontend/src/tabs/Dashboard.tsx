import { useEffect, useRef, useState } from "react";
import type { AppState } from "../lib/useAppState";
import type { BlockerTheme } from "../lib/useTheme";
import { OpenInBrowser } from "../../bindings/app/app";
import { RefreshCw, ExternalLink, WifiOff } from "lucide-react";

export default function Dashboard({
  state,
  theme,
  onGoServers,
}: {
  state: AppState;
  theme: BlockerTheme;
  onGoServers?: () => void;
}) {
  const server = state.known?.find((s) => s.id === state.selectedID);
  const [reloadKey, setReloadKey] = useState(0);
  const iframeRef = useRef<HTMLIFrameElement>(null);

  // Push live theme changes to the embedded Web Console without reloading the iframe.
  useEffect(() => {
    try {
      iframeRef.current?.contentWindow?.postMessage(
        { type: "blocker-theme", theme },
        "*",
      );
    } catch {
      // ignore cross-origin postMessage restrictions
    }
  }, [theme]);

  if (state.link !== "ready" || !server) {
    return (
      <div className="dashboard-pane">
        <div className="page-header">
          <div>
            <h2>Dashboard</h2>
            <p className="page-subtitle">Live query analytics, categories, and upstream DNS.</p>
          </div>
        </div>
        <div className="dashboard-empty glass-card">
          <WifiOff size={40} className="dashboard-empty-icon" />
          <p className="dashboard-empty-title">
            Connect to a BlockerD Server to view its Live Dashboard
          </p>
          {onGoServers && (
            <button className="btn btn-primary" onClick={onGoServers}>
              Go to Network &amp; Servers
            </button>
          )}
        </div>
      </div>
    );
  }

  const base = server.api.replace(/\/+$/, "");
  const src = `${base}/?embedTheme=${encodeURIComponent(theme)}`;

  return (
    <div className="dashboard-pane">
      <div className="dashboard-toolbar">
        <div>
          <h2 className="dashboard-title">Dashboard</h2>
          <p className="page-subtitle">
            {server.name} · {server.api}
          </p>
        </div>
        <div className="row">
          <button
            className="btn btn-secondary btn-sm"
            onClick={() => setReloadKey((k) => k + 1)}
          >
            <RefreshCw size={13} />
            <span>Reload</span>
          </button>
          <button
            className="btn btn-secondary btn-sm"
            onClick={() => OpenInBrowser(server.api)}
          >
            <ExternalLink size={13} />
            <span>Open in Browser</span>
          </button>
        </div>
      </div>

      <div className="dashboard-frame-wrap">
        <iframe
          ref={iframeRef}
          key={reloadKey}
          src={src}
          className="dashboard-frame"
          title="BlockerD dashboard"
        />
      </div>
    </div>
  );
}
