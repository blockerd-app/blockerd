import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, Category, CategoryUpdate, Client } from "../api";
import { useToast } from "../components/Toast";
import {
  AlertCircle,
  Ban,
  Coins,
  Dices,
  EyeOff,
  Gamepad2,
  Globe,
  Heart,
  Laptop,
  Layers,
  Lock,
  type LucideIcon,
  Newspaper,
  Pill,
  PlayCircle,
  RefreshCw,
  Search,
  ShieldAlert,
  Users,
} from "lucide-react";

const ICON_MAP: Record<string, LucideIcon> = {
  "shield-alert": ShieldAlert,
  lock: Lock,
  coins: Coins,
  "eye-off": EyeOff,
  dice: Dices,
  ban: Ban,
  pill: Pill,
  heart: Heart,
  newspaper: Newspaper,
  users: Users,
  gamepad: Gamepad2,
  play: PlayCircle,
};

const GROUP_ORDER = [
  "Safety & Security",
  "Content & Parental Controls",
  "Productivity & Focus",
];

function CategoryScope({
  cat,
  clients,
  disabled,
  onChange,
}: {
  cat: Category;
  clients: Client[];
  disabled: boolean;
  onChange: (body: CategoryUpdate) => void;
}) {
  const byId = new Map(clients.map((c) => [c.id, c.name]));
  const free = clients.filter((c) => !cat.clients.includes(c.id));

  return (
    <div className="category-scope">
      <div className="scope">
        {cat.global ? (
          <span className="chip all">All clients</span>
        ) : !cat.clients.length ? (
          <span className="chip warn">No clients selected</span>
        ) : (
          cat.clients.map((id) => (
            <span className="chip" key={id}>
              {byId.get(id) ?? id}
              <button
                type="button"
                disabled={disabled}
                aria-label={`Remove ${byId.get(id) ?? id} from ${cat.name}`}
                onClick={() =>
                  onChange({
                    enabled: true,
                    global: false,
                    clients: cat.clients.filter((x) => x !== id),
                  })
                }
              >
                ×
              </button>
            </span>
          ))
        )}
        {!cat.global && free.length > 0 && (
          <select
            value=""
            disabled={disabled}
            className="select-input category-client-select"
            aria-label={`Add a client to ${cat.name}`}
            onChange={(e) => {
              if (!e.target.value) return;
              onChange({
                enabled: true,
                global: false,
                clients: [...cat.clients, e.target.value],
              });
            }}
          >
            <option value="">+ add client</option>
            {free.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>
        )}
        <button
          type="button"
          disabled={disabled}
          className="btn btn-sm btn-ghost"
          onClick={() =>
            onChange({
              enabled: true,
              global: !cat.global,
              clients: cat.global ? cat.clients : [],
            })
          }
        >
          {cat.global ? "Limit to clients" : "Apply to all"}
        </button>
      </div>
    </div>
  );
}

export default function Categories({ standalone = false, readOnly = false }: { standalone?: boolean; readOnly?: boolean }) {
  const qc = useQueryClient();
  const toast = useToast();
  const [search, setSearch] = useState("");
  const [targetClientId, setTargetClientId] = useState("");
  const [busyId, setBusyId] = useState<string | null>(null);

  const cats = useQuery({
    queryKey: ["categories"],
    queryFn: api.categories,
    refetchInterval: 4000,
  });

  const clients = useQuery({
    queryKey: ["clients"],
    queryFn: api.clients,
    enabled: !standalone,
    refetchInterval: 5000,
  });

  const invalidate = () => {
    qc.invalidateQueries({ queryKey: ["categories"] });
    qc.invalidateQueries({ queryKey: ["summary"] });
  };

  const update = useMutation({
    mutationFn: ({ id, body }: { id: string; body: CategoryUpdate; label: string; note?: string }) => {
      setBusyId(id);
      return api.setCategory(id, body);
    },
    onSuccess: (res, vars) => {
      if (vars.note) {
        toast.success(vars.note);
      } else if (vars.body.enabled !== undefined && vars.body.global === undefined) {
        toast.success(
          res.enabled
            ? `Enabled "${vars.label}" — syncing blocklist…`
            : `Disabled "${vars.label}"`,
        );
      } else {
        toast.info(`Updated scope for "${vars.label}"`);
      }
      invalidate();
    },
    onError: (err: Error) => {
      toast.error(err.message || "Failed to update category");
    },
    onSettled: () => setBusyId(null),
  });

  const refresh = useMutation({
    mutationFn: api.refreshCategories,
    onSuccess: () => {
      toast.success("Refreshing category feeds in the background");
      invalidate();
    },
    onError: (err: Error) => {
      toast.error(err.message || "Failed to trigger category refresh");
    },
  });

  const allCats = cats.data ?? [];
  const clientList = useMemo(() => {
    const raw = clients.data ?? [];
    return [...raw].sort((a, b) => Number(b.online) - Number(a.online) || a.name.localeCompare(b.name));
  }, [clients.data]);

  const targetClient = !standalone && targetClientId
    ? clientList.find((c) => c.id === targetClientId) ?? null
    : null;

  const isCatActiveForTarget = (c: Category) => {
    if (!targetClient) return c.enabled;
    return c.enabled && (c.global || c.clients.includes(targetClient.id));
  };

  const activeCount = allCats.filter(isCatActiveForTarget).length;
  const totalBlockedDomains = allCats
    .filter(isCatActiveForTarget)
    .reduce((sum, c) => sum + (c.count || 0), 0);

  const q = search.trim().toLowerCase();
  const filtered = q
    ? allCats.filter(
        (c) =>
          c.name.toLowerCase().includes(q) ||
          c.description.toLowerCase().includes(q) ||
          c.group.toLowerCase().includes(q),
      )
    : allCats;

  const grouped = new Map<string, Category[]>();
  for (const c of filtered) {
    const g = c.group || "Other";
    const list = grouped.get(g) ?? [];
    list.push(c);
    grouped.set(g, list);
  }
  const orderedGroups = [
    ...GROUP_ORDER.filter((g) => grouped.has(g)),
    ...Array.from(grouped.keys()).filter((g) => !GROUP_ORDER.includes(g)),
  ];

  const handleToggle = (cat: Category) => {
    if (!targetClient) {
      update.mutate({
        id: cat.id,
        label: cat.name,
        body: { enabled: !cat.enabled },
      });
      return;
    }

    const isGlobalOn = cat.enabled && cat.global;
    const isClientOn = cat.enabled && !cat.global && cat.clients.includes(targetClient.id);
    if (isGlobalOn) {
      toast.info(
        `"${cat.name}" is enabled globally for all clients. Switch to "All Clients (Global)" to limit its scope.`,
      );
      return;
    }

    if (isClientOn) {
      const nextClients = cat.clients.filter((id) => id !== targetClient.id);
      update.mutate({
        id: cat.id,
        label: cat.name,
        note: `Disabled "${cat.name}" for ${targetClient.name}`,
        body: {
          enabled: nextClients.length > 0,
          global: false,
          clients: nextClients,
        },
      });
    } else {
      const nextClients = cat.clients.includes(targetClient.id)
        ? cat.clients
        : [...cat.clients, targetClient.id];
      update.mutate({
        id: cat.id,
        label: cat.name,
        note: `Enabled "${cat.name}" for ${targetClient.name}`,
        body: {
          enabled: true,
          global: false,
          clients: nextClients,
        },
      });
    }
  };

  return (
    <section className="panel">
      <div className="panel-header">
        <div className="panel-title-group">
          <div className="panel-icon-badge">
            <Layers size={18} />
          </div>
          <div>
            <h2>Content Categories</h2>
            <p className="panel-subtitle">
              One-click category blocking globally or per client device, updated automatically from curated DNS feeds
            </p>
          </div>
        </div>
        <div className="category-header-actions">
          <span className={`badge ${activeCount > 0 ? "badge-allow" : "badge-neutral"}`}>
            {activeCount} active
            {totalBlockedDomains > 0 ? ` · ${totalBlockedDomains.toLocaleString()} domains` : ""}
          </span>
          {!readOnly && (
            <button
              type="button"
              className="btn btn-secondary"
              onClick={() => refresh.mutate()}
              disabled={refresh.isPending}
            >
              <RefreshCw size={14} className={refresh.isPending ? "spin" : ""} />
              <span>Update all now</span>
            </button>
          )}
        </div>
      </div>

      <div className="bar" style={{ marginBottom: targetClient ? 12 : 20 }}>
        <div className="category-search-wrap">
          <Search size={14} className="category-search-icon" />
          <input
            type="text"
            className="form-input category-search-input"
            placeholder="Filter categories (e.g. gambling, adult, social, malware)…"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
          {search && (
            <button
              type="button"
              className="clear-search-btn"
              aria-label="Clear filter"
              onClick={() => setSearch("")}
            >
              ×
            </button>
          )}
        </div>
        {!standalone && (
          <select
            aria-label="Configure categories for client"
            className="select-input"
            value={targetClientId}
            onChange={(e) => setTargetClientId(e.target.value)}
          >
            <option value="">All Clients (Global View)</option>
            {clientList.map((c) => (
              <option key={c.id} value={c.id}>
                Client: {c.name} ({c.online ? "Online" : "Offline"})
              </option>
            ))}
          </select>
        )}
      </div>

      {targetClient && (
        <div className="category-client-banner">
          <div className="category-client-banner-info">
            <Laptop size={15} />
            <span>
              Configuring categories for <strong>{targetClient.name}</strong>
            </span>
            <span className={`client-status-pill ${targetClient.online ? "online" : "offline"}`}>
              <span className="status-dot" />
              {targetClient.online ? "Online" : "Offline"}
            </span>
            <span className="hint" style={{ fontSize: 12 }}>
              Toggling a switch enables or disables that category strictly for this device.
            </span>
          </div>
          <button
            type="button"
            className="btn btn-sm btn-ghost"
            onClick={() => setTargetClientId("")}
          >
            Back to All Clients
          </button>
        </div>
      )}

      {cats.isLoading ? (
        <div className="loading-container" style={{ minHeight: "20vh" }}>
          <div className="loading-spinner" />
          <p className="loading-text">Loading categories…</p>
        </div>
      ) : !orderedGroups.length ? (
        <p className="empty">No categories match "{search}".</p>
      ) : (
        <div className="category-groups">
          {orderedGroups.map((group) => (
            <div key={group} className="category-group">
              <div className="category-group-title">{group}</div>
              <div className="category-grid">
                {(grouped.get(group) ?? []).map((cat) => {
                  const Icon = ICON_MAP[cat.icon] ?? Layers;
                  const isBusy = busyId === cat.id;
                  const isGlobalOn = cat.enabled && cat.global;
                  const isClientOn =
                    !!targetClient && cat.enabled && !cat.global && cat.clients.includes(targetClient.id);
                  const isCardOn = targetClient ? isGlobalOn || isClientOn : cat.enabled;
                  const syncing = isCardOn && cat.count === 0 && !cat.error && !cat.updated;
                  return (
                    <div
                      key={cat.id}
                      className={`category-card ${isCardOn ? "enabled" : ""}`}
                    >
                      <div className="category-card-top">
                        <div className={`category-card-icon ${isCardOn ? "enabled" : ""}`}>
                          <Icon size={18} />
                        </div>
                        <div className="category-card-text">
                          <div className="category-card-title-row">
                            <div className="category-card-name">{cat.name}</div>
                            {targetClient && isGlobalOn && (
                              <span className="badge badge-neutral" title="Enabled globally for all clients">
                                <Globe size={10} style={{ marginRight: 3 }} />
                                Global
                              </span>
                            )}
                            {targetClient && isClientOn && (
                              <span className="badge badge-allow">This client</span>
                            )}
                          </div>
                          <p className="category-card-desc">{cat.description}</p>
                        </div>
                        <button
                          type="button"
                          role="switch"
                          aria-checked={isCardOn}
                          aria-label={
                            targetClient
                              ? `Toggle ${cat.name} for ${targetClient.name}`
                              : `Toggle ${cat.name}`
                          }
                          title={
                            targetClient && isGlobalOn
                              ? "Active globally for all clients — switch to All Clients view to narrow scope"
                              : undefined
                          }
                          disabled={readOnly || isBusy || (!!targetClient && isGlobalOn)}
                          className={`switch-toggle ${isCardOn ? "on" : ""}`}
                          onClick={() => handleToggle(cat)}
                        >
                          <span className="switch-thumb" />
                        </button>
                      </div>

                      <div className="category-meta">
                        <span className="category-stat">
                          {syncing
                            ? "Syncing feed…"
                            : targetClient
                              ? isGlobalOn
                                ? `Global · ${cat.count.toLocaleString()} domains`
                                : isClientOn
                                  ? `${cat.count.toLocaleString()} domains`
                                  : `Off for ${targetClient.name}`
                              : cat.enabled
                                ? `${cat.count.toLocaleString()} domains`
                                : "Off"}
                        </span>
                        <span
                          className="category-updated"
                          title={cat.sources.join("\n")}
                        >
                          {cat.updated
                            ? `Updated ${new Date(cat.updated * 1000).toLocaleDateString()}`
                            : `${cat.sources.length} ${cat.sources.length === 1 ? "feed" : "feeds"}`}
                        </span>
                      </div>

                      {isCardOn && cat.error && (
                        <div className="category-error">
                          <AlertCircle size={13} />
                          <span>{cat.error}</span>
                        </div>
                      )}

                      {!standalone && !targetClient && cat.enabled && (
                        <CategoryScope
                          cat={cat}
                          clients={clientList}
                          disabled={readOnly || isBusy}
                          onChange={(body) =>
                            update.mutate({ id: cat.id, label: cat.name, body })
                          }
                        />
                      )}

                      {!standalone && !readOnly && !targetClient && !cat.enabled && clientList.length > 0 && (
                        <div className="category-scope">
                          <div className="scope">
                            <select
                              value=""
                              disabled={isBusy}
                              className="select-input category-client-select"
                              aria-label={`Enable ${cat.name} for a specific client`}
                              onChange={(e) => {
                                const cid = e.target.value;
                                if (!cid) return;
                                const cname = clientList.find((c) => c.id === cid)?.name ?? cid;
                                update.mutate({
                                  id: cat.id,
                                  label: cat.name,
                                  note: `Enabled "${cat.name}" for ${cname}`,
                                  body: {
                                    enabled: true,
                                    global: false,
                                    clients: [cid],
                                  },
                                });
                              }}
                            >
                              <option value="">+ Enable for a specific client…</option>
                              {clientList.map((c) => (
                                <option key={c.id} value={c.id}>
                                  {c.name} ({c.online ? "Online" : "Offline"})
                                </option>
                              ))}
                            </select>
                          </div>
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            </div>
          ))}
        </div>
      )}

      <p className="hint" style={{ marginTop: 18, fontSize: 12, opacity: 0.78 }}>
        Curated category feeds include MIT-licensed community blocklists from{" "}
        <a href="https://github.com/StevenBlack/hosts" target="_blank" rel="noreferrer">
          StevenBlack/hosts
        </a>{" "}
        and{" "}
        <a href="https://github.com/blocklistproject/Lists" target="_blank" rel="noreferrer">
          The Block List Project
        </a>
        .{" "}
        <a href="https://downloads.blockerd.app/lists/CREDITS.txt" target="_blank" rel="noreferrer">
          View licenses
        </a>
      </p>
    </section>
  );
}
