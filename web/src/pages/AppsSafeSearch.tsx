import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, BlockedService, Client, ClientGroup, SafeSearchEngine } from '../api'
import { useToast } from '../components/Toast'
import Modal from '../components/Modal'
import {
  Smartphone,
  ShieldCheck,
  Search,
  Globe,
  Users,
  Laptop,
  SlidersHorizontal,
  Sparkles,
  Gamepad2,
  MessageSquare,
  Tv,
  Share2,
} from 'lucide-react'

const GROUP_ICONS: Record<string, typeof Smartphone> = {
  'Social Media': Share2,
  'Video & Streaming': Tv,
  Gaming: Gamepad2,
  Messaging: MessageSquare,
  'AI Assistants': Sparkles,
}

type ScopeTarget = {
  kind: 'service' | 'safesearch'
  id: string
  name: string
  enabled: boolean
  global: boolean
  group_ids: string[]
  client_ids: string[]
  mode?: string
}

function scopeSummary(
  item: { enabled: boolean; global: boolean; group_ids: string[]; client_ids: string[] },
  groupById: Map<string, ClientGroup>,
  clientById: Map<string, Client>,
): string {
  if (!item.enabled) return 'Off'
  if (item.global) return 'All devices'
  const labels: string[] = []
  for (const gid of item.group_ids) {
    labels.push(groupById.get(gid)?.name ?? gid)
  }
  for (const cid of item.client_ids) {
    labels.push(clientById.get(cid)?.name ?? cid)
  }
  if (labels.length === 0) return 'No targets'
  if (labels.length <= 2) return labels.join(', ')
  return `${labels[0]}, ${labels[1]} +${labels.length - 2}`
}

export default function AppsSafeSearch({
  standalone = false,
  readOnly = false,
}: {
  standalone?: boolean
  readOnly?: boolean
}) {
  const qc = useQueryClient()
  const toast = useToast()

  const servicesQ = useQuery({ queryKey: ['services'], queryFn: api.services })
  const safeSearchQ = useQuery({ queryKey: ['safesearch'], queryFn: api.safeSearch })
  const groupsQ = useQuery({ queryKey: ['groups'], queryFn: api.groups, enabled: !standalone })
  const clientsQ = useQuery({ queryKey: ['clients'], queryFn: api.clients, enabled: !standalone })

  const services = servicesQ.data ?? []
  const safeEngines = safeSearchQ.data ?? []
  const groups = groupsQ.data ?? []
  const clients = clientsQ.data ?? []

  const groupById = useMemo(() => new Map(groups.map((g) => [g.id, g])), [groups])
  const clientById = useMemo(() => new Map(clients.map((c) => [c.id, c])), [clients])

  // Filters for App Blocking
  const [groupFilter, setGroupFilter] = useState('All')
  const [onlyBlocked, setOnlyBlocked] = useState(false)
  const [search, setSearch] = useState('')

  // Scope Picker Modal state
  const [scopeTarget, setScopeTarget] = useState<ScopeTarget | null>(null)
  const [draftGlobal, setDraftGlobal] = useState(true)
  const [draftGroups, setDraftGroups] = useState<string[]>([])
  const [draftClients, setDraftClients] = useState<string[]>([])
  const [scopeDeviceFilter, setScopeDeviceFilter] = useState('')

  const updateService = useMutation({
    mutationFn: (v: {
      id: string
      label: string
      body: { enabled?: boolean; global?: boolean; group_ids?: string[]; client_ids?: string[] }
    }) => api.setService(v.id, v.body),
    onSuccess: (saved, vars) => {
      qc.invalidateQueries({ queryKey: ['services'] })
      qc.invalidateQueries({ queryKey: ['summary'] })
      toast.success(
        saved.enabled
          ? `Blocked ${vars.label}${saved.global ? ' (all devices)' : ''}`
          : `Unblocked ${vars.label}`,
      )
    },
    onError: (err: Error) => toast.error(err.message || 'Failed to update app block'),
  })

  const updateSafeSearch = useMutation({
    mutationFn: (v: {
      id: string
      label: string
      body: {
        enabled?: boolean
        mode?: string
        global?: boolean
        group_ids?: string[]
        client_ids?: string[]
      }
    }) => api.setSafeSearch(v.id, v.body),
    onSuccess: (saved, vars) => {
      qc.invalidateQueries({ queryKey: ['safesearch'] })
      toast.success(
        saved.enabled
          ? `Enabled ${vars.label}${saved.supports_modes ? ` (${saved.mode})` : ''}`
          : `Disabled ${vars.label}`,
      )
    },
    onError: (err: Error) => toast.error(err.message || 'Failed to update SafeSearch'),
  })

  const openScope = (t: ScopeTarget) => {
    setScopeTarget(t)
    setDraftGlobal(t.global)
    setDraftGroups([...t.group_ids])
    setDraftClients([...t.client_ids])
    setScopeDeviceFilter('')
  }

  const toggleId = (list: string[], id: string, setter: (v: string[]) => void) => {
    setter(list.includes(id) ? list.filter((x) => x !== id) : [...list, id])
  }

  const saveScope = () => {
    if (!scopeTarget) return
    const hasScopedTargets = draftGroups.length > 0 || draftClients.length > 0
    const body = {
      enabled: draftGlobal || hasScopedTargets,
      global: draftGlobal,
      group_ids: draftGlobal ? [] : draftGroups,
      client_ids: draftGlobal ? [] : draftClients,
    }
    if (scopeTarget.kind === 'service') {
      updateService.mutate(
        { id: scopeTarget.id, label: scopeTarget.name, body },
        { onSuccess: () => setScopeTarget(null) },
      )
    } else {
      updateSafeSearch.mutate(
        { id: scopeTarget.id, label: scopeTarget.name, body: { ...body, mode: scopeTarget.mode } },
        { onSuccess: () => setScopeTarget(null) },
      )
    }
  }

  const serviceGroups = useMemo(() => {
    const seen = new Set<string>()
    const out: string[] = []
    for (const s of services) {
      if (!seen.has(s.group)) {
        seen.add(s.group)
        out.push(s.group)
      }
    }
    return out
  }, [services])

  const activeServiceCount = services.filter((s) => s.enabled).length
  const activeSafeCount = safeEngines.filter((s) => s.enabled).length

  const filteredServices = useMemo(() => {
    const q = search.trim().toLowerCase()
    return services.filter((s) => {
      if (groupFilter !== 'All' && s.group !== groupFilter) return false
      if (onlyBlocked && !s.enabled) return false
      if (!q) return true
      const filteredScopeClients = useMemo(() => {
    const q = scopeDeviceFilter.trim().toLowerCase()
    const sorted = [...clients].sort(
      (a, b) => Number(b.online) - Number(a.online) || a.name.localeCompare(b.name),
    )
    if (!q) return sorted
    return sorted.filter(
      (c) => c.name.toLowerCase().includes(q) || c.ips.some((ip) => ip.toLowerCase().includes(q)),
    )
  }, [clients, scopeDeviceFilter])

  const isSavingScope = updateService.isPending || updateSafeSearch.isPending
  const willEnableScope = draftGlobal || draftGroups.length > 0 || draftClients.length > 0

  return (
        s.name.toLowerCase().includes(q) ||
        s.group.toLowerCase().includes(q) ||
        s.description.toLowerCase().includes(q) ||
        s.domains.some((d) => d.includes(q))
      )
    })
  }, [services, groupFilter, onlyBlocked, search])

  const filteredScopeClients = useMemo(() => {
    const q = scopeDeviceFilter.trim().toLowerCase()
    const sorted = [...clients].sort(
      (a, b) => Number(b.online) - Number(a.online) || a.name.localeCompare(b.name),
    )
    if (!q) return sorted
    return sorted.filter(
      (c) => c.name.toLowerCase().includes(q) || c.ips.some((ip) => ip.toLowerCase().includes(q)),
    )
  }, [clients, scopeDeviceFilter])

  const isSavingScope = updateService.isPending || updateSafeSearch.isPending
  const willEnableScope = draftGlobal || draftGroups.length > 0 || draftClients.length > 0

  return (
    <div className="apps-page">
      {/* Section 1: SafeSearch & Restricted Mode */}
      <section className="panel">
        <div className="panel-header">
          <div className="panel-title-group">
            <div className="panel-icon-badge">
              <ShieldCheck size={18} />
            </div>
            <div>
              <h2>SafeSearch &amp; Restricted Mode</h2>
              <p className="panel-subtitle">
                Enforce SafeSearch and YouTube Restricted Mode at the DNS layer — works across
                every browser and app
              </p>
            </div>
          </div>
          {activeSafeCount > 0 && (
            <span className="badge badge-allow">{activeSafeCount} active</span>
          )}
        </div>

        <div className="ss-grid">
          {safeEngines.map((eng: SafeSearchEngine) => {
            const busy = updateSafeSearch.isPending && updateSafeSearch.variables?.id === eng.id
            const scopeTxt = scopeSummary(eng, groupById, clientById)
            const filteredScopeClients = useMemo(() => {
    const q = scopeDeviceFilter.trim().toLowerCase()
    const sorted = [...clients].sort(
      (a, b) => Number(b.online) - Number(a.online) || a.name.localeCompare(b.name),
    )
    if (!q) return sorted
    return sorted.filter(
      (c) => c.name.toLowerCase().includes(q) || c.ips.some((ip) => ip.toLowerCase().includes(q)),
    )
  }, [clients, scopeDeviceFilter])

  const isSavingScope = updateService.isPending || updateSafeSearch.isPending
  const willEnableScope = draftGlobal || draftGroups.length > 0 || draftClients.length > 0

  return (
              <div key={eng.id} className={`ss-card ${eng.enabled ? 'enabled' : ''}`}>
                <div className="ss-card-top">
                  <div className="ss-card-head">
                    <div>
                      <div className="category-card-name">{eng.name}</div>
                      <p className="category-card-desc">{eng.description}</p>
                    </div>
                    <button
                      type="button"
                      role="switch"
                      aria-checked={eng.enabled}
                      aria-label={`Toggle ${eng.name}`}
                      disabled={readOnly || busy}
                      className={`switch-toggle ${eng.enabled ? 'on' : ''}`}
                      onClick={() =>
                        updateSafeSearch.mutate({
                          id: eng.id,
                          label: eng.name,
                          body: {
                            enabled: !eng.enabled,
                            mode: eng.mode,
                            global: eng.enabled ? eng.global : true,
                            group_ids: eng.enabled ? eng.group_ids : [],
                            client_ids: eng.enabled ? eng.client_ids : [],
                          },
                        })
                      }
                    >
                      <span className="switch-thumb" />
                    </button>
                  </div>

                  <div className="ss-target-row">
                    <span className="ss-target-label">CNAME</span>
                    <code className="ss-target-code">{eng.target}</code>
                  </div>

                  {eng.supports_modes && (
                    <div className="ss-mode-row">
                      <span className="ss-target-label">Mode</span>
                      <div className="segmented-control ss-mode-seg">
                        <button
                          type="button"
                          disabled={readOnly || busy}
                          className={`segment-btn ${eng.mode !== 'moderate' ? 'active' : ''}`}
                          onClick={() =>
                            updateSafeSearch.mutate({
                              id: eng.id,
                              label: eng.name,
                              body: {
                                enabled: true,
                                mode: 'strict',
                                global: eng.global,
                                group_ids: eng.group_ids,
                                client_ids: eng.client_ids,
                              },
                            })
                          }
                        >
                          Strict
                        </button>
                        <button
                          type="button"
                          disabled={readOnly || busy}
                          className={`segment-btn ${eng.mode === 'moderate' ? 'active' : ''}`}
                          onClick={() =>
                            updateSafeSearch.mutate({
                              id: eng.id,
                              label: eng.name,
                              body: {
                                enabled: true,
                                mode: 'moderate',
                                global: eng.global,
                                group_ids: eng.group_ids,
                                client_ids: eng.client_ids,
                              },
                            })
                          }
                        >
                          Moderate
                        </button>
                      </div>
                    </div>
                  )}
                </div>

                <div className="ss-card-footer">
                  <span className="ss-scope-text">
                    {eng.enabled ? (
                      <>
                        <Globe size={12} /> {scopeTxt}
                      </>
                    ) : (
                      'Off'
                    )}
                  </span>
                  {!standalone && !readOnly && (
                    <button
                      type="button"
                      className="btn btn-sm btn-ghost"
                      onClick={() =>
                        openScope({
                          kind: 'safesearch',
                          id: eng.id,
                          name: eng.name,
                          enabled: eng.enabled,
                          global: eng.enabled ? eng.global : false,
                          group_ids: eng.group_ids,
                          client_ids: eng.client_ids,
                          mode: eng.mode,
                        })
                      }
                    >
                      <SlidersHorizontal size={12} />
                      <span>Scope</span>
                    </button>
                  )}
                </div>
              </div>
            )
          })}
        </div>
      </section>

      {/* Section 2: 1-Click App & Service Blocking */}
      <section className="panel">
        <div className="panel-header">
          <div className="panel-title-group">
            <div className="panel-icon-badge">
              <Smartphone size={18} />
            </div>
            <div>
              <h2>1-Click App &amp; Service Blocking</h2>
              <p className="panel-subtitle">
                Block popular apps, games, and social platforms globally or for specific Groups &amp;
                Devices
              </p>
            </div>
          </div>
          {activeServiceCount > 0 && (
            <span className="badge badge-block">{activeServiceCount} blocked</span>
          )}
        </div>

        <div className="apps-toolbar">
          <div className="client-filter-pills" role="group" aria-label="Filter apps by group">
            <button
              type="button"
              className={`client-filter-pill ${groupFilter === 'All' ? 'active' : ''}`}
              onClick={() => setGroupFilter('All')}
            >
              All <span className="pill-num">{services.length}</span>
            </button>
            {serviceGroups.map((g) => (
              <button
                key={g}
                type="button"
                className={`client-filter-pill ${groupFilter === g ? 'active' : ''}`}
                onClick={() => setGroupFilter(g)}
              >
                {g}
              </button>
            ))}
          </div>

          <div className="apps-toolbar-right">
            <label className="checkbox-chip">
              <input
                type="checkbox"
                checked={onlyBlocked}
                onChange={(e) => setOnlyBlocked(e.target.checked)}
              />
              <span>Blocked only</span>
            </label>
            <div className="search-input-wrapper" style={{ width: 220 }}>
              <Search size={14} className="search-icon" />
              <input
                type="text"
                className="search-input"
                placeholder="Search apps or domains…"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
              {search && (
                <button
                  type="button"
                  className="clear-search-btn"
                  aria-label="Clear search"
                  onClick={() => setSearch('')}
                >
                  ×
                </button>
              )}
            </div>
          </div>
        </div>

        {filteredServices.length === 0 ? (
          <p className="empty">No apps match the current filter.</p>
        ) : (
          <div className="apps-grid">
            {filteredServices.map((svc: BlockedService) => {
              const Icon = GROUP_ICONS[svc.group] ?? Smartphone
              const busy = updateService.isPending && updateService.variables?.id === svc.id
              const scopeTxt = scopeSummary(svc, groupById, clientById)
              const filteredScopeClients = useMemo(() => {
    const q = scopeDeviceFilter.trim().toLowerCase()
    const sorted = [...clients].sort(
      (a, b) => Number(b.online) - Number(a.online) || a.name.localeCompare(b.name),
    )
    if (!q) return sorted
    return sorted.filter(
      (c) => c.name.toLowerCase().includes(q) || c.ips.some((ip) => ip.toLowerCase().includes(q)),
    )
  }, [clients, scopeDeviceFilter])

  const isSavingScope = updateService.isPending || updateSafeSearch.isPending
  const willEnableScope = draftGlobal || draftGroups.length > 0 || draftClients.length > 0

  return (
                <div key={svc.id} className={`app-card ${svc.enabled ? 'enabled' : ''}`}>
                  <div className="app-card-top">
                    <div className={`category-card-icon ${svc.enabled ? 'blocked' : ''}`}>
                      <Icon size={17} />
                    </div>
                    <div className="category-card-text">
                      <div className="app-card-title-row">
                        <span className="category-card-name">{svc.name}</span>
                        <span className="app-group-tag">{svc.group}</span>
                      </div>
                      <p className="category-card-desc">{svc.description}</p>
                    </div>
                    <button
                      type="button"
                      role="switch"
                      aria-checked={svc.enabled}
                      aria-label={`Block ${svc.name}`}
                      disabled={readOnly || busy}
                      className={`switch-toggle ${svc.enabled ? 'on' : ''}`}
                      onClick={() =>
                        updateService.mutate({
                          id: svc.id,
                          label: svc.name,
                          body: {
                            enabled: !svc.enabled,
                            global: svc.enabled ? svc.global : true,
                            group_ids: svc.enabled ? svc.group_ids : [],
                            client_ids: svc.enabled ? svc.client_ids : [],
                          },
                        })
                      }
                    >
                      <span className="switch-thumb" />
                    </button>
                  </div>

                  <div className="app-card-footer">
                    <span className="app-card-meta" title={svc.domains.join(', ')}>
                      {svc.enabled ? (
                        <span className="app-scope-active">{scopeTxt}</span>
                      ) : (
                        <span>{svc.domains.length} domains</span>
                      )}
                    </span>
                    {!standalone && !readOnly && (
                      <button
                        type="button"
                        className="btn btn-sm btn-ghost"
                        onClick={() =>
                          openScope({
                            kind: 'service',
                            id: svc.id,
                            name: svc.name,
                            enabled: svc.enabled,
                            global: svc.enabled ? svc.global : false,
                            group_ids: svc.group_ids,
                            client_ids: svc.client_ids,
                          })
                        }
                      >
                        <SlidersHorizontal size={12} />
                        <span>Scope</span>
                      </button>
                    )}
                  </div>
                </div>
              )
            })}
          </div>
        )}
      </section>

      {/* Scope Picker Modal */}
      <Modal
        isOpen={!!scopeTarget}
        onClose={() => !isSavingScope && setScopeTarget(null)}
        title={scopeTarget ? scopeTarget.name : 'Scope'}
        subtitle={
          scopeTarget
            ? scopeTarget.kind === 'service'
              ? 'Choose which groups or devices this app block applies to'
              : 'Choose which groups or devices this SafeSearch policy applies to'
            : undefined
        }
        maxWidth="580px"
        maxHeight="84vh"
        bodyClassName="modal-body-sticky"
      >
        {scopeTarget && (
          <div className="modal-sticky-form">
            <div className="modal-scroll-area scope-modal-body">
              <div
                className={`scope-global-toggle ${draftGlobal ? 'active' : ''}`}
                onClick={() => setDraftGlobal(!draftGlobal)}
              >
                <Globe size={18} className="scope-global-icon" />
                <div className="scope-global-text">
                  <strong>Apply to all devices on the network</strong>
                  <span>
                    {draftGlobal
                      ? 'Active network-wide — switch off to limit to specific groups or devices'
                      : 'Switch on to apply globally instead of specific groups or devices'}
                  </span>
                </div>
                <button
                  type="button"
                  role="switch"
                  aria-checked={draftGlobal}
                  aria-label="Apply to all devices on the network"
                  className={`switch-toggle ${draftGlobal ? 'on' : ''}`}
                  onClick={(e) => {
                    e.stopPropagation()
                    setDraftGlobal(!draftGlobal)
                  }}
                >
                  <span className="switch-thumb" />
                </button>
              </div>

              <div className={`scope-targets-wrap ${draftGlobal ? 'is-disabled' : ''}`} aria-disabled={draftGlobal}>
                  <div className="scope-section">
                    <div className="scope-section-head">
                      <span className="scope-section-label">
                        <Users size={13} />
                        <span>Client Groups</span>
                        <span className="grp-tab-count">{draftGroups.length}</span>
                      </span>
                      {groups.length > 1 && (
                        <div className="imp-quick-actions">
                          <button
                            type="button"
                            className="imp-text-btn"
                            onClick={() => setDraftGroups(groups.map((g) => g.id))}
                            disabled={draftGlobal || draftGroups.length === groups.length}
                          >
                            Select all
                          </button>
                          <span className="imp-dot-sep">·</span>
                          <button
                            type="button"
                            className="imp-text-btn"
                            onClick={() => setDraftGroups([])}
                            disabled={draftGlobal || draftGroups.length === 0}
                          >
                            Clear
                          </button>
                        </div>
                      )}
                    </div>
                    {groups.length === 0 ? (
                      <div className="imp-empty-state">
                        No client groups yet — create groups under <strong>Clients → Client Groups</strong>.
                      </div>
                    ) : (
                      <div className="grp-cat-chips">
                        {groups.map((g) => (
                          <button
                            key={g.id}
                            type="button"
                            disabled={draftGlobal}
                            className={`grp-cat-chip ${draftGroups.includes(g.id) ? 'active' : ''}`}
                            onClick={() => toggleId(draftGroups, g.id, setDraftGroups)}
                          >
                            <span className={`grp-dot grp-color-${g.color || 'periwinkle'}`} />
                            <span>{g.name}</span>
                            <span className="scope-chip-count">{g.clients.length}</span>
                          </button>
                        ))}
                      </div>
                    )}
                  </div>

                  <div className="scope-section">
                    <div className="scope-section-head">
                      <span className="scope-section-label">
                        <Laptop size={13} />
                        <span>Individual Devices</span>
                        <span className="grp-tab-count">{draftClients.length}</span>
                      </span>
                      {clients.length > 0 && (
                        <div className="imp-quick-actions">
                          <button
                            type="button"
                            className="imp-text-btn"
                            onClick={() => setDraftClients(clients.map((c) => c.id))}
                            disabled={draftGlobal || draftClients.length === clients.length}
                          >
                            Select all
                          </button>
                          <span className="imp-dot-sep">·</span>
                          <button
                            type="button"
                            className="imp-text-btn"
                            onClick={() => setDraftClients([])}
                            disabled={draftGlobal || draftClients.length === 0}
                          >
                            Clear
                          </button>
                        </div>
                      )}
                    </div>

                    {clients.length > 5 && (
                      <div className="search-input-wrapper">
                        <Search size={14} className="search-icon" />
                        <input
                          type="text"
                          className="search-input"
                          placeholder="Filter devices by name or IP…"
                          value={scopeDeviceFilter}
                          disabled={draftGlobal}
                          onChange={(e) => setScopeDeviceFilter(e.target.value)}
                        />
                        {scopeDeviceFilter && !draftGlobal && (
                          <button
                            type="button"
                            className="clear-search-btn"
                            aria-label="Clear filter"
                            onClick={() => setScopeDeviceFilter('')}
                          >
                            ×
                          </button>
                        )}
                      </div>
                    )}

                    {clients.length === 0 ? (
                      <div className="imp-empty-state">No devices detected yet.</div>
                    ) : filteredScopeClients.length === 0 ? (
                      <div className="imp-empty-state">
                        No devices match &ldquo;{scopeDeviceFilter}&rdquo;.
                      </div>
                    ) : (
                      <div className="grp-checklist" style={{ maxHeight: 220 }}>
                        {filteredScopeClients.map((c) => (
                          <label key={c.id} className="grp-check-item">
                            <input
                              type="checkbox"
                              disabled={draftGlobal}
                              checked={draftClients.includes(c.id)}
                              onChange={() => toggleId(draftClients, c.id, setDraftClients)}
                            />
                            <span
                              className={`inline-status-dot ${c.online ? 'online' : 'offline'}`}
                            />
                            <span className="grp-check-name">{c.name}</span>
                            {c.ips[0] && c.ips[0] !== c.name && (
                              <code className="grp-check-ip">{c.ips[0]}</code>
                            )}
                          </label>
                        ))}
                      </div>
                    )}
                  </div>
              </div>
            </div>

            <div className="modal-footer-sticky">
              <span className="modal-footer-meta">
                {draftGlobal
                  ? 'All devices on the network'
                  : willEnableScope
                    ? `${draftGroups.length} ${draftGroups.length === 1 ? 'group' : 'groups'} · ${draftClients.length} ${draftClients.length === 1 ? 'device' : 'devices'}`
                    : 'No targets selected — policy will turn off'}
              </span>
              <div className="modal-footer-actions">
                <button
                  type="button"
                  className="btn btn-secondary"
                  onClick={() => setScopeTarget(null)}
                  disabled={isSavingScope}
                >
                  Cancel
                </button>
                <button
                  type="button"
                  className={`btn ${willEnableScope ? 'btn-primary' : 'btn-danger'}`}
                  disabled={isSavingScope}
                  onClick={saveScope}
                >
                  {isSavingScope ? 'Saving…' : willEnableScope ? 'Apply Scope' : 'Turn Off'}
                </button>
              </div>
            </div>
          </div>
        )}
      </Modal>
    </div>
  )
}
