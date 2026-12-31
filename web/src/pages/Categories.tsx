import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, Category, CategoryUpdate, Client, ClientGroup } from "../api";
import { useToast } from "../components/Toast";
import Select from "../components/Select";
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
  groups,
  activeGroups,
  disabled,
  onChange,
  onAddGroup,
  onRemoveGroup,
}: {
  cat: Category;
  clients: Client[];
  groups: ClientGroup[];
  activeGroups: ClientGroup[];
  disabled: boolean;
  onChange: (body: CategoryUpdate) => void;
  onAddGroup: (g: ClientGroup) => void;
  onRemoveGroup: (g: ClientGroup) => void;
}) {
  const byId = new Map(clients.map((c) => [c.id, c.name]));
  const freeClients = clients.filter((c) => !cat.clients.includes(c.id));
  const activeGroupIds = new Set(activeGroups.map((g) => g.id));
  const freeGroups = groups.filter((g) => !activeGroupIds.has(g.id));
  const isGlobal = cat.enabled && cat.global;
  const hasScopedTargets = activeGroups.length > 0 || (cat.enabled && cat.clients.length > 0);
  const addOptions = [
    ...freeGroups.map((g) => ({
      value: `group:${g.id}`,
      label: `${g.name} (${g.clients.length} ${g.clients.length === 1 ? "device" : "devices"})`,
      group: "Client Groups",
    })),
    ...freeClients.map((c) => ({
      value: `client:${c.id}`,
      label: c.name,
      group: "Client Devices",
    })),
  ];

  return (
    <div className="category-scope">
      <div className="scope">
        {isGlobal ? (
          <span className="chip all">All clients</span>
        ) : !hasScopedTargets ? (
          <span className="chip warn">No groups or clients selected</span>
        ) : (
          <>
            {activeGroups.map((g) => (
              <span className="chip" key={`grp-${g.id}`}>
                <span
                  className={`grp-dot grp-color-${g.color || "periwinkle"}`}
                  style={{ marginRight: 5 }}
                />
                {g.name}
                <button
                  type="button"
                  disabled={disabled}
                  aria-label={`Remove ${g.name} group from ${cat.name}`}
                  onClick={() => onRemoveGroup(g)}
                >
                  ×
                </button>
              </span>
            ))}
            {cat.enabled &&
              cat.clients.map((id) => (
                <span className="chip" key={id}>
                  {byId.get(id) ?? id}
                  <button
                    type="button"
                    disabled={disabled}
                    aria-label={`Remove ${byId.get(id) ?? id} from ${cat.name}`}
                    onClick={() =>
                      onChange({
                        enabled: cat.clients.length > 1,
                        global: false,
                        clients: cat.clients.filter((x) => x !== id),
                      })
                    }
                  >
                    ×
                  </button>
                </span>
              ))}
          </>
        )}
        {!isGlobal && addOptions.length > 0 && (
          <Select
            size="sm"
            value=""
            placeholder="+ add group or client"
            disabled={disabled}
            className="category-client-select"
            ariaLabel={`Add a group or client to ${cat.name}`}
            onChange={(val) => {
              if (!val) return;
              if (val.startsWith("group:")) {
                const gid = val.slice("group:".length);
                const g = groups.find((x) => x.id === gid);
                if (g) onAddGroup(g);
              } else if (val.startsWith("client:")) {
                const cid = val.slice("client:".length);
                onChange({
                  enabled: true,
                  global: false,
                  clients: cat.clients.includes(cid) ? cat.clients : [...cat.clients, cid],
                });
              }
            }}
            options={addOptions}
          />
        )}
        {cat.enabled && (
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
            {cat.global ? "Limit to specific" : "Apply to all"}
          </button>
        )}
      </div>
    </div>
  );
}

export default function Categories({ standalone = false, readOnly = false }: { standalone?: boolean; readOnly?: boolean }) {
  const qc = useQueryClient();
  const toast = useToast();
  const [search, setSearch] = useState("");
  const [targetValue, setTargetValue] = useState("");
  const [busyId, setBusyId] = useState<string | null>(null);

  const cats = useQuery({
    queryKey: ["categories"],
    queryFn: api.categories,
    refetchInterval: 30000,
  });

  const clients = useQuery({
    queryKey: ["clients"],
    queryFn: api.clients,
    enabled: !standalone,
    refetchInterval: 60000,
  });

  const groupsQ = useQuery({
    queryKey: ["groups"],
    queryFn: api.groups,
    enabled: !standalone,
    refetchInterval: 60000,
  });

  const invalidate = () => {
    qc.invalidateQueries({ queryKey: ["categories"] });
    qc.invalidateQueries({ queryKey: ["groups"] });
    qc.invalidateQueries({ queryKey: ["summary"] });
  };

  const updateGroup = useMutation({
    mutationFn: ({
      group,
      categories,
      catId,
    }: {
      group: ClientGroup;
      categories: string[];
      catId: string;
      note: string;
    }) => {
      setBusyId(catId);
      return api.updateGroup(group.id, {
        name: group.name,
        color: group.color,
        description: group.description,
        clients: group.clients,
        categories,
      });
    },
    onSuccess: (_, vars) => {
      toast.success(vars.note);
      invalidate();
    },
    onError: (err: Error) => {
      toast.error(err.message || "Failed to update group categories");
    },
    onSettled: () => setBusyId(null),
  });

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

  const groupList = useMemo(() => {
    const raw = groupsQ.data ?? [];
    return [...raw].sort((a, b) => a.name.localeCompare(b.name));
  }, [groupsQ.data]);

  const groupsByCat = useMemo(() => {
    const m = new Map<string, ClientGroup[]>();
    for (const g of groupList) {
      for (const cid of g.categories) {
        const arr = m.get(cid) ?? [];
        arr.push(g);
        m.set(cid, arr);
      }
    }
    return m;
  }, [groupList]);

  const targetGroup =
    !standalone && targetValue.startsWith("group:")
      ? groupList.find((g) => g.id === targetValue.slice("group:".length)) ?? null
      : null;

  const targetClient =
    !standalone && targetValue.startsWith("client:")
      ? clientList.find((c) => c.id === targetValue.slice("client:".length)) ?? null
      : null;

  const targetClientGroups = useMemo(
    () => (targetClient ? groupList.filter((g) => g.clients.includes(targetClient.id)) : []),
    [targetClient, groupList],
  );

  const isCatActiveForTarget = (c: Category) => {
    if (targetGroup) {
      return (c.enabled && c.global) || targetGroup.categories.includes(c.id);
    }
    if (targetClient) {
      const viaGroup = targetClientGroups.some((g) => g.categories.includes(c.id));
      return (c.enabled && (c.global || c.clients.includes(targetClient.id))) || viaGroup;
    }
    return c.enabled || (groupsByCat.get(c.id)?.length ?? 0) > 0;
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

  const toggleGroupCategory = (g: ClientGroup, cat: Category, enable: boolean) => {
    const has = g.categories.includes(cat.id);
    if (enable && has) return;
    if (!enable && !has) return;
    const nextCats = enable
      ? [...g.categories, cat.id]
      : g.categories.filter((id) => id !== cat.id);
    updateGroup.mutate({
      group: g,
      categories: nextCats,
      catId: cat.id,
      note: enable
        ? `Enabled "${cat.name}" for group "${g.name}"`
        : `Removed "${cat.name}" from group "${g.name}"`,
    });
  };

  const handleToggle = (cat: Category) => {
    if (targetGroup) {
      const isGlobalOn = cat.enabled && cat.global;
      if (isGlobalOn) {
        toast.info(
          `"${cat.name}" is enabled globally for all clients. Switch to "All Clients (Global)" to limit its scope.`,
        );
        return;
      }
      const isGroupOn = targetGroup.categories.includes(cat.id);
      toggleGroupCategory(targetGroup, cat, !isGroupOn);
      return;
    }

    if (!targetClient) {
      const activeGrps = groupsByCat.get(cat.id) ?? [];
      if (!cat.enabled && activeGrps.length > 0) {
        update.mutate({
          id: cat.id,
          label: cat.name,
          body: { enabled: true, global: true },
        });
        return;
      }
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
            <div className="panel-title-inline">
              <h2>Content Categories</h2>
              <span className={`badge ${activeCount > 0 ? "badge-allow" : "badge-neutral"}`}>
                {activeCount} active
                {totalBlockedDomains > 0 ? ` · ${totalBlockedDomains.toLocaleString()} domains` : ""}
              </span>
            </div>
            <p className="panel-subtitle">
              One-click category blocking globally, per client group, or per device from curated DNS feeds
            </p>
          </div>
        </div>
        {!readOnly && (
          <div className="category-header-actions">
            <button
              type="button"
              className="btn btn-secondary"
              onClick={() => refresh.mutate()}
              disabled={refresh.isPending}
            >
              <RefreshCw size={14} className={refresh.isPending ? "spin" : ""} />
              <span>Update all now</span>
            </button>
          </div>
        )}
      </div>

      <div className="bar" style={{ marginBottom: targetClient || targetGroup ? 12 : 20 }}>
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
          <Select
            align="right"
            ariaLabel="Configure categories for group or client"
            value={targetValue}
            onChange={setTargetValue}
            options={[
              { value: "", label: "All Clients (Global View)" },
              ...groupList.map((g) => ({
                value: `group:${g.id}`,
                label: `Group: ${g.name} (${g.clients.length} ${g.clients.length === 1 ? "device" : "devices"})`,
                group: "Client Groups",
              })),
              ...clientList.map((c) => ({
                value: `client:${c.id}`,
                label: `Client: ${c.name} (${c.online ? "Online" : "Offline"})`,
                group: "Client Devices",
              })),
            ]}
          />
        )}
      </div>

      {targetGroup && (
        <div className="category-client-banner">
          <div className="category-client-banner-info">
            <Users size={15} />
            <span>
              Configuring always-on categories for group{" "}
              <span className="grp-badge-pill" style={{ verticalAlign: "middle" }}>
                <span className={`grp-dot grp-color-${targetGroup.color || "periwinkle"}`} />
                <strong>{targetGroup.name}</strong>
              </span>
            </span>
            <span className="badge badge-neutral">
              {targetGroup.clients.length} {targetGroup.clients.length === 1 ? "device" : "devices"}
            </span>
            <span className="hint" style={{ fontSize: 12 }}>
              Toggling a switch updates 24/7 category blocking for every device in this group.
            </span>
          </div>
          <button
            type="button"
            className="btn btn-sm btn-ghost"
            onClick={() => setTargetValue("")}
          >
            Back to All Clients
          </button>
        </div>
      )}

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
            onClick={() => setTargetValue("")}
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
                  const activeGroupsForCat = groupsByCat.get(cat.id) ?? [];
                  const isGroupOn = !!targetGroup && targetGroup.categories.includes(cat.id);
                  const clientViaGroups = targetClient
                    ? targetClientGroups.filter((g) => g.categories.includes(cat.id))
                    : [];
                  const isClientOn =
                    !!targetClient && cat.enabled && !cat.global && cat.clients.includes(targetClient.id);
                  const isCardOn = targetGroup
                    ? isGlobalOn || isGroupOn
                    : targetClient
                      ? isGlobalOn || isClientOn || clientViaGroups.length > 0
                      : cat.enabled || activeGroupsForCat.length > 0;
                  const syncing = isCardOn && cat.count === 0 && !cat.error && !cat.updated;
                  const quickEnableOptions = [
                    ...groupList.map((g) => ({
                      value: `group:${g.id}`,
                      label: `${g.name} (${g.clients.length} ${g.clients.length === 1 ? "device" : "devices"})`,
                      group: "Client Groups",
                    })),
                    ...clientList.map((c) => ({
                      value: `client:${c.id}`,
                      label: `${c.name} (${c.online ? "Online" : "Offline"})`,
                      group: "Client Devices",
                    })),
                  ];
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
                            {(targetClient || targetGroup) && isGlobalOn && (
                              <span className="badge badge-neutral" title="Enabled globally for all clients">
                                <Globe size={10} style={{ marginRight: 3 }} />
                                Global
                              </span>
                            )}
                            {targetGroup && isGroupOn && (
                              <span className="badge badge-allow">This group</span>
                            )}
                            {targetClient && isClientOn && (
                              <span className="badge badge-allow">This client</span>
                            )}
                            {targetClient &&
                              clientViaGroups.map((g) => (
                                <span
                                  key={g.id}
                                  className="badge badge-neutral"
                                  title={`Inherited from group "${g.name}"`}
                                >
                                  via {g.name}
                                </span>
                              ))}
                          </div>
                          <p className="category-card-desc">{cat.description}</p>
                        </div>
                        <button
                          type="button"
                          role="switch"
                          aria-checked={isCardOn}
                          aria-label={
                            targetGroup
                              ? `Toggle ${cat.name} for group ${targetGroup.name}`
                              : targetClient
                                ? `Toggle ${cat.name} for ${targetClient.name}`
                                : `Toggle ${cat.name}`
                          }
                          title={
                            (targetClient || targetGroup) && isGlobalOn
                              ? "Active globally for all clients — switch to All Clients view to narrow scope"
                              : undefined
                          }
                          disabled={readOnly || isBusy || ((!!targetClient || !!targetGroup) && isGlobalOn)}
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
                            : targetGroup
                              ? isGlobalOn
                                ? `Global · ${cat.count.toLocaleString()} domains`
                                : isGroupOn
                                  ? `${cat.count.toLocaleString()} domains`
                                  : `Off for ${targetGroup.name}`
                              : targetClient
                                ? isGlobalOn
                                  ? `Global · ${cat.count.toLocaleString()} domains`
                                  : isClientOn || clientViaGroups.length > 0
                                    ? `${cat.count.toLocaleString()} domains`
                                    : `Off for ${targetClient.name}`
                                : isCardOn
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

                      {!standalone && !targetClient && !targetGroup && isCardOn && (
                        <CategoryScope
                          cat={cat}
                          clients={clientList}
                          groups={groupList}
                          activeGroups={activeGroupsForCat}
                          disabled={readOnly || isBusy}
                          onChange={(body) =>
                            update.mutate({ id: cat.id, label: cat.name, body })
                          }
                          onAddGroup={(g) => toggleGroupCategory(g, cat, true)}
                          onRemoveGroup={(g) => toggleGroupCategory(g, cat, false)}
                        />
                      )}

                      {!standalone &&
                        !readOnly &&
                        !targetClient &&
                        !targetGroup &&
                        !isCardOn &&
                        quickEnableOptions.length > 0 && (
                          <div className="category-scope">
                            <div className="scope">
                              <Select
                                size="sm"
                                value=""
                                placeholder="+ Enable for a group or client…"
                                disabled={isBusy}
                                className="category-client-select cselect-full"
                                ariaLabel={`Enable ${cat.name} for a group or client`}
                                onChange={(val) => {
                                  if (!val) return;
                                  if (val.startsWith("group:")) {
                                    const gid = val.slice("group:".length);
                                    const g = groupList.find((x) => x.id === gid);
                                    if (g) toggleGroupCategory(g, cat, true);
                                  } else if (val.startsWith("client:")) {
                                    const cid = val.slice("client:".length);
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
                                  }
                                }}
                                options={quickEnableOptions}
                              />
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

      <p className="credits-footer">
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
