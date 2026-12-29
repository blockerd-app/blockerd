import { useState } from "react";
import { useAppState } from "./lib/useAppState";
import { ThemeProvider, useTheme } from "./lib/useTheme";
import { ToastProvider } from "./components/Toast";
import Protection from "./tabs/Protection";
import Dashboard from "./tabs/Dashboard";
import Rules from "./tabs/Rules";
import Servers from "./tabs/Servers";
import Settings from "./tabs/Settings";
import {
  Shield,
  ShieldCheck,
  ShieldAlert,
  LayoutDashboard,
  Globe,
  SlidersHorizontal,
  Server,
} from "lucide-react";

type Section = "protection" | "dashboard" | "rules" | "servers" | "settings";

const SECTIONS: { id: Section; label: string; icon: typeof Shield }[] = [
  { id: "protection", label: "Protection", icon: ShieldCheck },
  { id: "dashboard", label: "Dashboard", icon: LayoutDashboard },
  { id: "rules", label: "Domain Rules", icon: ShieldAlert },
  { id: "servers", label: "Network & Servers", icon: Globe },
  { id: "settings", label: "Settings", icon: SlidersHorizontal },
];

function AppShell() {
  const state = useAppState();
  const { theme } = useTheme();
  const [section, setSection] = useState<Section>("protection");

  if (!state) {
    return (
      <div className="app-root">
        <div className="ambient-bg" aria-hidden="true">
          <div className="ambient-orb orb-a" />
          <div className="ambient-orb orb-b" />
        </div>
        <div className="loading-container">
          <div className="loading-spinner" />
          <p className="muted">Starting BlockerD…</p>
        </div>
      </div>
    );
  }

  const healthy = state.healthy === true;
  const server = state.known?.find((s) => s.id === state.selectedID);
  const rulesCount = state.rules?.length ?? 0;
  const serversCount = state.known?.length ?? 0;
  const statusLabel = healthy
    ? "Protected"
    : state.link === "ready"
      ? !state.dnsOn
        ? "DNS Off"
        : "Paused"
      : "Offline";

  const badgeFor = (id: Section): number | null => {
    if (id === "rules" && rulesCount > 0) return rulesCount;
    if (id === "servers" && serversCount > 0) return serversCount;
    return null;
  };

  return (
    <div className="app-root">
      {/* Drifting SpeedPulse ambient glow background */}
      <div className="ambient-bg" aria-hidden="true">
        <div className="ambient-orb orb-a" />
        <div className="ambient-orb orb-b" />
      </div>

      <div className="app-layout">
        {/* Glassmorphism Sidebar */}
        <aside className="sidebar" aria-label="Navigation">
          <div className="sidebar-brand">
            <div className={`sidebar-shield ${healthy ? "healthy" : "paused"}`}>
              <Shield size={20} />
            </div>
            <div className="sidebar-brand-text">
              <div className="brand-name">BlockerD</div>
              <div className="sidebar-status">
                <span className={`pulse-dot ${healthy ? "active" : "paused"}`} />
                <span>{statusLabel}</span>
              </div>
            </div>
          </div>

          <nav className="sidebar-nav" role="tablist" aria-orientation="vertical">
            {SECTIONS.map((s) => {
              const Icon = s.icon;
              const active = section === s.id;
              const count = badgeFor(s.id);
              return (
                <button
                  key={s.id}
                  role="tab"
                  aria-selected={active}
                  className={`sidebar-row ${active ? "active" : ""}`}
                  onClick={() => setSection(s.id)}
                >
                  <Icon size={16} className="sidebar-row-icon" />
                  <span className="sidebar-row-label">{s.label}</span>
                  {count !== null && <span className="sidebar-badge">{count}</span>}
                </button>
              );
            })}
          </nav>

          <div className="sidebar-footer">
            {server ? (
              <div className="sidebar-server-card">
                <div className="sidebar-server-head">
                  <span className="sidebar-server-label">
                    <Server size={11} />
                    <span>Active Server</span>
                  </span>
                  <span
                    className={`pulse-dot ${state.link === "ready" ? "active" : "paused"}`}
                  />
                </div>
                <div className="sidebar-server-name">{server.name}</div>
                <div className="sidebar-server-url">{server.api}</div>
                {state.info && (
                  <div className="sidebar-server-port">DNS Port {state.info.dns_port}</div>
                )}
              </div>
            ) : (
              <div className="sidebar-empty-note">DNS Ad &amp; Tracker Blocker</div>
            )}
          </div>
        </aside>

        {/* Main Content Area */}
        <main className={`main-pane ${section === "dashboard" ? "main-pane-dashboard" : ""}`}>
          {section === "protection" && (
            <Protection state={state} onGoServers={() => setSection("servers")} />
          )}
          {section === "dashboard" && (
            <Dashboard
              state={state}
              theme={theme}
              onGoServers={() => setSection("servers")}
            />
          )}
          {section === "rules" && <Rules state={state} />}
          {section === "servers" && <Servers state={state} />}
          {section === "settings" && <Settings state={state} />}
        </main>
      </div>
    </div>
  );
}

export default function App() {
  return (
    <ThemeProvider>
      <ToastProvider>
        <AppShell />
      </ToastProvider>
    </ThemeProvider>
  );
}
