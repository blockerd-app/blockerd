import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, Schedule, ScheduleAction } from '../api'
import { useToast } from '../components/Toast'
import { useConfirm } from '../components/ConfirmDialog'
import Modal from '../components/Modal'
import Pagination, { useClientPagination } from '../components/Pagination'
import {
  Clock,
  Plus,
  Pencil,
  Trash2,
  Moon,
  Briefcase,
  Utensils,
  Globe,
  ShieldBan,
  Layers,
  Ban,
  Users,
  Laptop,
} from 'lucide-react'

const WEEKDAYS = [
  { id: 0, short: 'Sun', letter: 'S' },
  { id: 1, short: 'Mon', letter: 'M' },
  { id: 2, short: 'Tue', letter: 'T' },
  { id: 3, short: 'Wed', letter: 'W' },
  { id: 4, short: 'Thu', letter: 'T' },
  { id: 5, short: 'Fri', letter: 'F' },
  { id: 6, short: 'Sat', letter: 'S' },
]

const SCHEDULE_TEMPLATES: {
  label: string
  subtitle: string
  icon: typeof Moon
  defaults: Omit<Schedule, 'id' | 'created_at' | 'active_now'>
}[] = [
  {
    label: 'Kids Bedtime',
    subtitle: 'Sun–Thu · 21:00–07:00 · Pause internet',
    icon: Moon,
    defaults: {
      name: 'Kids Bedtime',
      enabled: true,
      days: [0, 1, 2, 3, 4],
      start_time: '21:00',
      end_time: '07:00',
      timezone: '',
      global: false,
      group_ids: [],
      client_ids: [],
      action: 'block_all',
      categories: [],
      domains: [],
    },
  },
  {
    label: 'Work Focus Mode',
    subtitle: 'Mon–Fri · 09:00–17:00 · Block distractions',
    icon: Briefcase,
    defaults: {
      name: 'Work Focus Mode',
      enabled: true,
      days: [1, 2, 3, 4, 5],
      start_time: '09:00',
      end_time: '17:00',
      timezone: '',
      global: false,
      group_ids: [],
      client_ids: [],
      action: 'block_categories',
      categories: ['social', 'gaming', 'streaming'],
      domains: [],
    },
  },
  {
    label: 'Family Dinner Time',
    subtitle: 'Daily · 18:00–20:00 · Block streaming & gaming',
    icon: Utensils,
    defaults: {
      name: 'Family Dinner Time',
      enabled: true,
      days: [0, 1, 2, 3, 4, 5, 6],
      start_time: '18:00',
      end_time: '20:00',
      timezone: '',
      global: true,
      group_ids: [],
      client_ids: [],
      action: 'block_categories',
      categories: ['gaming', 'streaming', 'social'],
      domains: [],
    },
  },
]

function isOvernight(start: string, end: string): boolean {
  return !!start && !!end && start > end
}

export default function Schedules({
  standalone = false,
  readOnly = false,
}: {
  standalone?: boolean
  readOnly?: boolean
}) {
  const qc = useQueryClient()
  const toast = useToast()
  const confirmDialog = useConfirm()

  const schedQ = useQuery({
    queryKey: ['schedules'],
    queryFn: api.schedules,
    refetchInterval: 15000,
  })
  const groupsQ = useQuery({
    queryKey: ['groups'],
    queryFn: api.groups,
    enabled: !standalone,
  })
  const clientsQ = useQuery({
    queryKey: ['clients'],
    queryFn: api.clients,
    enabled: !standalone,
  })
  const catsQ = useQuery({
    queryKey: ['categories'],
    queryFn: api.categories,
  })

  const schedules = schedQ.data?.schedules ?? []
  const groups = groupsQ.data ?? []
  const clients = clientsQ.data ?? []
  const categories = catsQ.data ?? []

  const groupById = new Map(groups.map((g) => [g.id, g]))
  const clientById = new Map(clients.map((c) => [c.id, c]))
  const catById = new Map(categories.map((c) => [c.id, c]))

  const pager = useClientPagination(schedules, 'schedules', 10)

  // Modal state
  const [modalOpen, setModalOpen] = useState(false)
  const [editing, setEditing] = useState<Schedule | null>(null)
  const [name, setName] = useState('')
  const [enabled, setEnabled] = useState(true)
  const [days, setDays] = useState<number[]>([0, 1, 2, 3, 4])
  const [startTime, setStartTime] = useState('21:00')
  const [endTime, setEndTime] = useState('07:00')
  const [global, setGlobal] = useState(standalone)
  const [groupIds, setGroupIds] = useState<string[]>([])
  const [clientIds, setClientIds] = useState<string[]>([])
  const [action, setAction] = useState<ScheduleAction>('block_categories')
  const [selectedCats, setSelectedCats] = useState<string[]>([])
  const [domainsText, setDomainsText] = useState('')

  const refreshAll = () => {
    qc.invalidateQueries({ queryKey: ['schedules'] })
    qc.invalidateQueries({ queryKey: ['summary'] })
  }

  const save = useMutation({
    mutationFn: () => {
      const domains = domainsText
        .split(/[\n,]+/)
        .map((s) => s.trim())
        .filter(Boolean)
      const payload: Omit<Schedule, 'id' | 'created_at' | 'active_now'> = {
        name: name.trim(),
        enabled,
        days,
        start_time: startTime,
        end_time: endTime,
        timezone: '',
        global: standalone || global,
        group_ids: standalone || global ? [] : groupIds,
        client_ids: standalone || global ? [] : clientIds,
        action,
        categories: action === 'block_categories' ? selectedCats : [],
        domains: action === 'block_all' ? [] : domains,
      }
      return editing ? api.updateSchedule(editing.id, payload) : api.createSchedule(payload)
    },
    onSuccess: (saved) => {
      toast.success(editing ? `Updated schedule "${saved.name}"` : `Created schedule "${saved.name}"`)
      setModalOpen(false)
      refreshAll()
    },
    onError: (err: Error) => toast.error(err.message || 'Failed to save schedule'),
  })

  const toggleEnabled = useMutation({
    mutationFn: (sc: Schedule) =>
      api.updateSchedule(sc.id, {
        name: sc.name,
        enabled: !sc.enabled,
        days: sc.days,
        start_time: sc.start_time,
        end_time: sc.end_time,
        timezone: sc.timezone,
        global: sc.global,
        group_ids: sc.group_ids,
        client_ids: sc.client_ids,
        action: sc.action,
        categories: sc.categories,
        domains: sc.domains,
      }),
    onSuccess: (saved) => {
      toast.info(`${saved.name} ${saved.enabled ? 'enabled' : 'disabled'}`)
      refreshAll()
    },
    onError: (err: Error) => toast.error(err.message || 'Failed to toggle schedule'),
  })

  const del = useMutation({
    mutationFn: (sc: Schedule) => api.deleteSchedule(sc.id),
    onSuccess: (_, sc) => {
      toast.info(`Deleted schedule "${sc.name}"`)
      refreshAll()
    },
    onError: (err: Error) => toast.error(err.message || 'Failed to delete schedule'),
  })

  const openCreate = (tpl?: Omit<Schedule, 'id' | 'created_at' | 'active_now'>) => {
    setEditing(null)
    setName(tpl?.name ?? '')
    setEnabled(tpl?.enabled ?? true)
    setDays(tpl?.days ? [...tpl.days] : [0, 1, 2, 3, 4])
    setStartTime(tpl?.start_time ?? '21:00')
    setEndTime(tpl?.end_time ?? '07:00')
    const defaultGlobal = standalone || (tpl ? tpl.global : groups.length === 0 && clients.length === 0)
    setGlobal(defaultGlobal)
    // Auto-select a matching group if a template is used (e.g. "Kids" for Kids Bedtime).
    if (tpl && !defaultGlobal && groups.length > 0) {
      const hint = tpl.name.toLowerCase().split(' ')[0]
      const match = groups.find((g) => g.name.toLowerCase().includes(hint))
      setGroupIds(match ? [match.id] : [])
    } else {
      setGroupIds([])
    }
    setClientIds([])
    setAction(tpl?.action ?? 'block_categories')
    const validCats = new Set(categories.map((c) => c.id))
    setSelectedCats((tpl?.categories ?? []).filter((id) => validCats.has(id)))
    setDomainsText((tpl?.domains ?? []).join('\n'))
    setModalOpen(true)
  }

  const openEdit = (sc: Schedule) => {
    setEditing(sc)
    setName(sc.name)
    setEnabled(sc.enabled)
    setDays([...sc.days])
    setStartTime(sc.start_time)
    setEndTime(sc.end_time)
    setGlobal(standalone || sc.global)
    setGroupIds([...sc.group_ids])
    setClientIds([...sc.client_ids])
    setAction(sc.action)
    setSelectedCats([...sc.categories])
    setDomainsText(sc.domains.join('\n'))
    setModalOpen(true)
  }

  const toggleDay = (d: number) => {
    setDays((prev) => (prev.includes(d) ? prev.filter((x) => x !== d) : [...prev, d].sort()))
  }

  const toggleStr = (list: string[], id: string, setter: (v: string[]) => void) => {
    setter(list.includes(id) ? list.filter((x) => x !== id) : [...list, id])
  }

  return (
    <section className="panel">
      <div className="panel-header">
        <div className="panel-title-group">
          <div className="panel-icon-badge">
            <Clock size={18} />
          </div>
          <div>
            <h2>Schedules &amp; Bedtime Profiles</h2>
            <p className="panel-subtitle">
              Automatically enforce bedtime pauses, focus hours, or scheduled category blocks by day
              and time
            </p>
          </div>
        </div>
        <div className="sched-header-right">
          {schedQ.data?.server_time && (
            <span className="sched-clock-pill" title="Schedules evaluate using the server's local clock">
              <Clock size={13} />
              <span>
                {WEEKDAYS[schedQ.data.server_weekday]?.short} {schedQ.data.server_time}{' '}
                {schedQ.data.server_tz}
              </span>
            </span>
          )}
          {!readOnly && (
            <button type="button" className="btn btn-primary" onClick={() => openCreate()}>
              <Plus size={14} />
              <span>New Schedule</span>
            </button>
          )}
        </div>
      </div>

      {/* Quick-start templates */}
      {!readOnly && (
        <div className="sched-templates">
          <span className="sched-templates-label">Quick templates:</span>
          {SCHEDULE_TEMPLATES.map((tpl) => {
            const Icon = tpl.icon
            return (
              <button
                key={tpl.label}
                type="button"
                className="sched-template-chip"
                onClick={() => openCreate(tpl.defaults)}
              >
                <Icon size={13} />
                <span>{tpl.label}</span>
              </button>
            )
          })}
        </div>
      )}

      {schedQ.isLoading ? (
        <div className="loading-container" style={{ minHeight: '16vh' }}>
          <div className="loading-spinner" />
          <p className="loading-text">Loading schedules…</p>
        </div>
      ) : schedules.length === 0 ? (
        <div className="dbg-empty">
          <Clock size={28} />
          <p>
            No schedules configured yet. Pick a quick template above or click{' '}
            <strong>New Schedule</strong> to set up Kids Bedtime, Work Focus Mode, or scheduled
            category blocks.
          </p>
        </div>
      ) : (
        <>
          <div className="table-responsive" style={{ marginTop: 14 }}>
            <table className="modern-table fixed-table">
              <thead>
                <tr>
                  <th className="col-toggle">Enabled</th>
                  <th className="col-fluid">Schedule</th>
                  <th className="col-window">Window</th>
                  <th className="col-scope">Applies To</th>
                  <th className="col-threat">Action</th>
                  {!readOnly && <th className="col-actions-2 text-right">Actions</th>}
                </tr>
              </thead>
              <tbody>
                {pager.pageItems.map((sc) => {
                  const isToggling = toggleEnabled.isPending && toggleEnabled.variables?.id === sc.id
                  const overnight = isOvernight(sc.start_time, sc.end_time)
                  return (
                    <tr key={sc.id}>
                      <td>
                        <button
                          type="button"
                          role="switch"
                          aria-checked={sc.enabled}
                          aria-label={`Enable ${sc.name}`}
                          disabled={readOnly || isToggling}
                          className={`switch-toggle ${sc.enabled ? 'on' : ''}`}
                          onClick={() => toggleEnabled.mutate(sc)}
                        >
                          <span className="switch-thumb" />
                        </button>
                      </td>
                      <td>
                        <div className="sched-name-cell">
                          <strong>{sc.name}</strong>
                          {sc.active_now ? (
                            <span className="sched-status-pill active">
                              <span className="sched-live-dot" />
                              Active now
                            </span>
                          ) : sc.enabled ? (
                            <span className="sched-status-pill idle">Scheduled</span>
                          ) : (
                            <span className="sched-status-pill off">Disabled</span>
                          )}
                        </div>
                      </td>
                      <td>
                        <div className="sched-window-cell">
                          <span className="sched-time-range">
                            {sc.start_time} → {sc.end_time}
                            {overnight && <span className="sched-overnight-tag">Overnight</span>}
                          </span>
                          <div className="sched-day-dots">
                            {WEEKDAYS.map((d) => (
                              <span
                                key={d.id}
                                className={`sched-day-dot ${sc.days.includes(d.id) ? 'on' : ''}`}
                                title={d.short}
                              >
                                {d.letter}
                              </span>
                            ))}
                          </div>
                        </div>
                      </td>
                      <td>
                        <div className="grp-chips">
                          {sc.global ? (
                            <span className="badge badge-neutral">
                              <Globe size={11} />
                              <span>All devices</span>
                            </span>
                          ) : (
                            <>
                              {sc.group_ids.map((gid) => {
                                const g = groupById.get(gid)
                                return (
                                  <span key={gid} className="grp-badge-pill">
                                    <span className={`grp-dot grp-color-${g?.color ?? 'periwinkle'}`} />
                                    <span>{g?.name ?? gid}</span>
                                  </span>
                                )
                              })}
                              {sc.client_ids.map((cid) => (
                                <span key={cid} className="client-pill">
                                  {clientById.get(cid)?.name ?? cid}
                                </span>
                              ))}
                            </>
                          )}
                        </div>
                      </td>
                      <td>
                        {sc.action === 'block_all' ? (
                          <span className="badge badge-block">
                            <ShieldBan size={11} />
                            <span>Block all internet</span>
                          </span>
                        ) : sc.action === 'block_categories' ? (
                          <div className="grp-chips">
                            {sc.categories.map((cid) => (
                              <span key={cid} className="badge badge-block">
                                {catById.get(cid)?.name ?? cid}
                              </span>
                            ))}
                            {sc.domains.length > 0 && (
                              <span className="qtype-badge">+{sc.domains.length} domains</span>
                            )}
                          </div>
                        ) : (
                          <div className="grp-chips">
                            {sc.domains.slice(0, 3).map((d) => (
                              <code key={d} className="dbg-answer-chip">
                                {d}
                              </code>
                            ))}
                            {sc.domains.length > 3 && (
                              <span className="qtype-badge">+{sc.domains.length - 3} more</span>
                            )}
                          </div>
                        )}
                      </td>
                      {!readOnly && (
                        <td className="text-right">
                          <div className="grp-card-actions" style={{ justifyContent: 'flex-end' }}>
                            <button
                              type="button"
                              className="btn-icon-table"
                              title="Edit schedule"
                              onClick={() => openEdit(sc)}
                            >
                              <Pencil size={13} />
                            </button>
                            <button
                              type="button"
                              className="btn-icon-table ghost"
                              title="Delete schedule"
                              disabled={del.isPending}
                              onClick={async () => {
                                const ok = await confirmDialog({
                                  title: `Delete Schedule "${sc.name}"?`,
                                  message: `Devices and groups assigned to "${sc.name}" will no longer follow this schedule.`,
                                  confirmLabel: 'Delete Schedule',
                                  tone: 'danger',
                                })
                                if (ok) del.mutate(sc)
                              }}
                            >
                              <Trash2 size={13} />
                            </button>
                          </div>
                        </td>
                      )}
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>

          <Pagination
            page={pager.page}
            pageSize={pager.pageSize}
            total={pager.total}
            onPageChange={pager.setPage}
            onPageSizeChange={pager.setPageSize}
          />
        </>
      )}

      {/* Create / Edit Schedule Modal */}
      <Modal
        isOpen={modalOpen}
        onClose={() => setModalOpen(false)}
        title={editing ? `Edit Schedule — ${editing.name}` : 'Create Schedule'}
        maxWidth="680px"
        maxHeight="75vh"
      >
        <form
          className="grp-modal-form"
          onSubmit={(e) => {
            e.preventDefault()
            if (name.trim()) save.mutate()
          }}
        >
          <div className="grp-modal-row">
            <div className="form-field" style={{ flex: 1 }}>
              <label htmlFor="sched-name">Schedule Name</label>
              <input
                id="sched-name"
                type="text"
                className="form-input"
                placeholder="e.g. Kids Bedtime, Work Focus Mode"
                value={name}
                onChange={(e) => setName(e.target.value)}
                required
              />
            </div>

            <div className="form-field">
              <label>Status</label>
              <label className="checkbox-chip" style={{ minHeight: 40 }}>
                <input
                  type="checkbox"
                  checked={enabled}
                  onChange={(e) => setEnabled(e.target.checked)}
                />
                <span>Enabled</span>
              </label>
            </div>
          </div>

          {/* Days of Week */}
          <div className="form-field">
            <div className="sched-days-head">
              <label>Days of Week</label>
              <div className="sched-day-presets">
                <button type="button" className="dbg-example-chip" onClick={() => setDays([0, 1, 2, 3, 4])}>
                  Sun–Thu
                </button>
                <button type="button" className="dbg-example-chip" onClick={() => setDays([1, 2, 3, 4, 5])}>
                  Weekdays
                </button>
                <button type="button" className="dbg-example-chip" onClick={() => setDays([0, 6])}>
                  Weekends
                </button>
                <button type="button" className="dbg-example-chip" onClick={() => setDays([0, 1, 2, 3, 4, 5, 6])}>
                  Daily
                </button>
              </div>
            </div>
            <div className="sched-days-row">
              {WEEKDAYS.map((d) => {
                const on = days.includes(d.id)
                return (
                  <button
                    key={d.id}
                    type="button"
                    className={`sched-day-btn ${on ? 'active' : ''}`}
                    onClick={() => toggleDay(d.id)}
                  >
                    {d.short}
                  </button>
                )
              })}
            </div>
          </div>

          {/* Time Window */}
          <div className="grp-modal-row">
            <div className="form-field" style={{ flex: 1 }}>
              <label htmlFor="sched-start">Start Time</label>
              <input
                id="sched-start"
                type="time"
                className="form-input"
                value={startTime}
                onChange={(e) => setStartTime(e.target.value)}
                required
              />
            </div>
            <div className="form-field" style={{ flex: 1 }}>
              <label htmlFor="sched-end">End Time</label>
              <input
                id="sched-end"
                type="time"
                className="form-input"
                value={endTime}
                onChange={(e) => setEndTime(e.target.value)}
                required
              />
            </div>
          </div>
          {isOvernight(startTime, endTime) && (
            <p className="hint" style={{ margin: '-6px 0 0' }}>
              Overnight schedule: starts at <strong>{startTime}</strong> on each selected day and
              ends at <strong>{endTime}</strong> the following morning.
            </p>
          )}

          {/* Targets */}
          {!standalone && (
            <div className="form-field">
              <label>Applies To</label>
              <label className="checkbox-chip" style={{ marginBottom: 8 }}>
                <input
                  type="checkbox"
                  checked={global}
                  onChange={(e) => setGlobal(e.target.checked)}
                />
                <span>Apply to all devices on the network</span>
              </label>

              {!global && (
                <div className="sched-targets-grid">
                  <div>
                    <div className="sched-sub-label">
                      <Users size={12} /> Client Groups ({groupIds.length})
                    </div>
                    {groups.length === 0 ? (
                      <p className="hint" style={{ margin: 0 }}>
                        No groups yet — create groups in the Clients tab.
                      </p>
                    ) : (
                      <div className="grp-cat-chips">
                        {groups.map((g) => (
                          <button
                            key={g.id}
                            type="button"
                            className={`grp-cat-chip ${groupIds.includes(g.id) ? 'active' : ''}`}
                            onClick={() => toggleStr(groupIds, g.id, setGroupIds)}
                          >
                            <span className={`grp-dot grp-color-${g.color || 'periwinkle'}`} />
                            <span>{g.name}</span>
                          </button>
                        ))}
                      </div>
                    )}
                  </div>

                  <div>
                    <div className="sched-sub-label">
                      <Laptop size={12} /> Individual Devices ({clientIds.length})
                    </div>
                    {clients.length === 0 ? (
                      <p className="hint" style={{ margin: 0 }}>
                        No devices detected yet.
                      </p>
                    ) : (
                      <div className="grp-checklist" style={{ maxHeight: 140 }}>
                        {clients.map((c) => (
                          <label key={c.id} className="grp-check-item">
                            <input
                              type="checkbox"
                              checked={clientIds.includes(c.id)}
                              onChange={() => toggleStr(clientIds, c.id, setClientIds)}
                            />
                            <span className="grp-check-name">{c.name}</span>
                          </label>
                        ))}
                      </div>
                    )}
                  </div>
                </div>
              )}
            </div>
          )}

          {/* Action */}
          <div className="form-field">
            <label>Enforcement Action</label>
            <div className="sched-action-cards">
              <button
                type="button"
                className={`sched-action-card ${action === 'block_categories' ? 'active' : ''}`}
                onClick={() => setAction('block_categories')}
              >
                <Layers size={15} />
                <strong>Block Categories</strong>
                <span>Block selected categories &amp; optional domains</span>
              </button>
              <button
                type="button"
                className={`sched-action-card ${action === 'block_domains' ? 'active' : ''}`}
                onClick={() => setAction('block_domains')}
              >
                <Ban size={15} />
                <strong>Block Domains</strong>
                <span>Block custom domains, wildcards, or regexes</span>
              </button>
              <button
                type="button"
                className={`sched-action-card ${action === 'block_all' ? 'active' : ''}`}
                onClick={() => setAction('block_all')}
              >
                <ShieldBan size={15} />
                <strong>Internet Bedtime</strong>
                <span>Block all DNS queries (Allow rules still win)</span>
              </button>
            </div>
          </div>

          {action === 'block_categories' && (
            <div className="form-field">
              <label>Categories to Block ({selectedCats.length} selected)</label>
              <div className="grp-cat-chips">
                {categories.map((cat) => (
                  <button
                    key={cat.id}
                    type="button"
                    className={`grp-cat-chip ${selectedCats.includes(cat.id) ? 'active' : ''}`}
                    onClick={() => toggleStr(selectedCats, cat.id, setSelectedCats)}
                  >
                    <span>{cat.name}</span>
                  </button>
                ))}
              </div>
            </div>
          )}

          {action !== 'block_all' && (
            <div className="form-field">
              <label htmlFor="sched-domains">
                {action === 'block_domains'
                  ? 'Domains / Patterns to Block (one per line)'
                  : 'Additional Domains to Block (optional, one per line)'}
              </label>
              <textarea
                id="sched-domains"
                className="form-input sched-domains-textarea"
                rows={3}
                placeholder={'youtube.com\n*.roblox.com\nreddit.com'}
                value={domainsText}
                onChange={(e) => setDomainsText(e.target.value)}
              />
            </div>
          )}

          <div className="modal-actions">
            <button type="button" className="btn btn-secondary" onClick={() => setModalOpen(false)}>
              Cancel
            </button>
            <button
              type="submit"
              className="btn btn-primary"
              disabled={!name.trim() || days.length === 0 || save.isPending}
            >
              {save.isPending ? 'Saving…' : editing ? 'Save Schedule' : 'Create Schedule'}
            </button>
          </div>
        </form>
      </Modal>
    </section>
  )
}
