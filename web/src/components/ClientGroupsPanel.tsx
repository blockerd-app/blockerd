import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { api, Category, Client, ClientGroup, GroupColor } from '../api'
import { useToast } from './Toast'
import { useConfirm } from './ConfirmDialog'
import Modal from './Modal'
import Pagination, { useClientPagination } from './Pagination'
import { Users, Plus, Pencil, Trash2, Laptop, Layers, Search } from 'lucide-react'

const COLORS: { id: GroupColor; label: string }[] = [
  { id: 'periwinkle', label: 'Periwinkle' },
  { id: 'sage', label: 'Sage' },
  { id: 'amber', label: 'Amber' },
  { id: 'rose', label: 'Rose' },
  { id: 'slate', label: 'Slate' },
]

const GROUP_PRESETS: { name: string; color: GroupColor; description: string; categories: string[] }[] = [
  {
    name: 'Kids',
    color: 'amber',
    description: 'Tablets, phones & consoles with kid-safe content filters and bedtime schedules',
    categories: ['adult', 'gambling', 'dating'],
  },
  {
    name: 'Work',
    color: 'periwinkle',
    description: 'Work laptops and office devices for weekday focus schedules',
    categories: ['malware'],
  },
  {
    name: 'IoT & Smart Home',
    color: 'sage',
    description: 'Smart TVs, cameras, and appliances with telemetry & tracking blocked',
    categories: ['telemetry', 'ads'],
  },
  {
    name: 'Guest Wi-Fi',
    color: 'slate',
    description: 'Visitor devices on guest network',
    categories: ['malware', 'adult'],
  },
]

interface ClientGroupsPanelProps {
  groups: ClientGroup[]
  clients: Client[]
  categories: Category[]
  readOnly?: boolean
}

export default function ClientGroupsPanel({
  groups,
  clients,
  categories,
  readOnly = false,
}: ClientGroupsPanelProps) {
  const qc = useQueryClient()
  const toast = useToast()
  const confirmDialog = useConfirm()

  const [search, setSearch] = useState('')
  const [modalOpen, setModalOpen] = useState(false)
  const [editing, setEditing] = useState<ClientGroup | null>(null)
  const [name, setName] = useState('')
  const [color, setColor] = useState<GroupColor>('periwinkle')
  const [description, setDescription] = useState('')
  const [selectedClients, setSelectedClients] = useState<string[]>([])
  const [selectedCats, setSelectedCats] = useState<string[]>([])
  const [clientFilter, setClientFilter] = useState('')
  const [modalTab, setModalTab] = useState<'devices' | 'categories'>('devices')

  const clientById = new Map(clients.map((c) => [c.id, c]))
  const catById = new Map(categories.map((c) => [c.id, c]))

  const refresh = () => {
    qc.invalidateQueries({ queryKey: ['groups'] })
    qc.invalidateQueries({ queryKey: ['schedules'] })
    qc.invalidateQueries({ queryKey: ['categories'] })
  }

  const save = useMutation({
    mutationFn: () => {
      const payload = {
        name: name.trim(),
        color,
        description: description.trim(),
        clients: selectedClients,
        categories: selectedCats,
      }
      return editing ? api.updateGroup(editing.id, payload) : api.createGroup(payload)
    },
    onSuccess: (saved) => {
      toast.success(editing ? `Updated group "${saved.name}"` : `Created group "${saved.name}"`)
      setModalOpen(false)
      refresh()
    },
    onError: (err: Error) => toast.error(err.message || 'Failed to save group'),
  })

  const del = useMutation({
    mutationFn: (g: ClientGroup) => api.deleteGroup(g.id),
    onSuccess: (_, g) => {
      toast.info(`Deleted group "${g.name}"`)
      refresh()
    },
    onError: (err: Error) => toast.error(err.message || 'Failed to delete group'),
  })

  const openCreate = (preset?: (typeof GROUP_PRESETS)[number]) => {
    setEditing(null)
    setName(preset?.name ?? '')
    setColor(preset?.color ?? 'periwinkle')
    setDescription(preset?.description ?? '')
    setSelectedClients([])
    const validCatIds = new Set(categories.map((c) => c.id))
    setSelectedCats((preset?.categories ?? []).filter((id) => validCatIds.has(id)))
    setClientFilter('')
    setModalTab('devices')
    setModalOpen(true)
  }

  const openEdit = (g: ClientGroup) => {
    setEditing(g)
    setName(g.name)
    setColor(g.color || 'periwinkle')
    setDescription(g.description || '')
    setSelectedClients([...g.clients])
    setSelectedCats([...g.categories])
    setClientFilter('')
    setModalTab('devices')
    setModalOpen(true)
  }

  const toggleItem = (list: string[], id: string, setter: (v: string[]) => void) => {
    setter(list.includes(id) ? list.filter((x) => x !== id) : [...list, id])
  }

  const q = search.trim().toLowerCase()
  const filtered = q
    ? groups.filter(
        (g) =>
          g.name.toLowerCase().includes(q) ||
          g.description.toLowerCase().includes(q) ||
          g.clients.some((cid) => (clientById.get(cid)?.name ?? cid).toLowerCase().includes(q)),
      )
    : groups

  const pager = useClientPagination(filtered, 'client-groups', 10)

  const filteredModalClients = clientFilter.trim()
    ? clients.filter(
        (c) =>
          c.name.toLowerCase().includes(clientFilter.trim().toLowerCase()) ||
          c.ips.some((ip) => ip.includes(clientFilter.trim())),
      )
    : clients

  return (
    <div className="grp-section">
      <div className="client-toolbar">
        <div className="search-input-wrapper" style={{ maxWidth: 320 }}>
          <Search size={14} className="search-icon" />
          <input
            type="text"
            className="search-input"
            placeholder="Search groups or members…"
            value={search}
            onChange={(e) => {
              setSearch(e.target.value)
              pager.resetPage()
            }}
          />
          {search && (
            <button
              type="button"
              className="clear-search-btn"
              aria-label="Clear search"
              onClick={() => {
                setSearch('')
                pager.resetPage()
              }}
            >
              ×
            </button>
          )}
        </div>

        {!readOnly && (
          <button type="button" className="btn btn-primary" onClick={() => openCreate()}>
            <Plus size={14} />
            <span>New Group</span>
          </button>
        )}
      </div>

      {!readOnly && groups.length === 0 && (
        <div className="grp-presets-box">
          <div className="grp-presets-header">
            <Users size={15} />
            <span>Quick-start group templates</span>
          </div>
          <div className="grp-presets-grid">
            {GROUP_PRESETS.map((p) => (
              <button
                key={p.name}
                type="button"
                className="grp-preset-card"
                onClick={() => openCreate(p)}
              >
                <div className="grp-preset-top">
                  <span className={`grp-dot grp-color-${p.color}`} />
                  <strong>{p.name}</strong>
                </div>
                <span className="grp-preset-desc">{p.description}</span>
              </button>
            ))}
          </div>
        </div>
      )}

      {groups.length === 0 ? (
        <p className="empty">
          No client groups yet. Group devices (like Kids, IoT, or Work) to assign shared content
          categories and target them together in Bedtime &amp; Focus schedules.
        </p>
      ) : filtered.length === 0 ? (
        <p className="empty">No client groups match your search.</p>
      ) : (
        <>
          <div className="grp-grid">
            {pager.pageItems.map((g) => (
              <div key={g.id} className="grp-card">
                <div className="grp-card-head">
                  <div className="grp-card-title">
                    <span className={`grp-dot grp-color-${g.color || 'periwinkle'}`} />
                    <div>
                      <h3>{g.name}</h3>
                      {g.description && <p className="grp-card-desc">{g.description}</p>}
                    </div>
                  </div>
                  {!readOnly && (
                    <div className="grp-card-actions">
                      <button
                        type="button"
                        className="btn-icon-table"
                        title="Edit group"
                        onClick={() => openEdit(g)}
                      >
                        <Pencil size={13} />
                      </button>
                      <button
                        type="button"
                        className="btn-icon-table ghost"
                        title="Delete group"
                        disabled={del.isPending}
                        onClick={async () => {
                          const ok = await confirmDialog({
                            title: `Delete Group "${g.name}"?`,
                            message: `Delete group "${g.name}"? Member devices will remain intact and will no longer inherit this group's policies.`,
                            confirmLabel: 'Delete Group',
                            tone: 'danger',
                          })
                          if (ok) del.mutate(g)
                        }}
                      >
                        <Trash2 size={13} />
                      </button>
                    </div>
                  )}
                </div>

                <div className="grp-card-section">
                  <span className="grp-card-label">
                    <Laptop size={12} /> Devices ({g.clients.length})
                  </span>
                  {g.clients.length === 0 ? (
                    <span className="grp-card-empty">No devices assigned</span>
                  ) : (
                    <div className="grp-chips">
                      {g.clients.slice(0, 6).map((cid) => (
                        <span key={cid} className="client-pill">
                          {clientById.get(cid)?.name ?? cid}
                        </span>
                      ))}
                      {g.clients.length > 6 && (
                        <span className="grp-more-pill">+{g.clients.length - 6} more</span>
                      )}
                    </div>
                  )}
                </div>

                <div className="grp-card-section">
                  <span className="grp-card-label">
                    <Layers size={12} /> Always-On Categories ({g.categories.length})
                  </span>
                  {g.categories.length === 0 ? (
                    <span className="grp-card-empty">No always-on categories (use Schedules or edit)</span>
                  ) : (
                    <div className="grp-chips">
                      {g.categories.map((catId) => (
                        <span key={catId} className="badge badge-block">
                          {catById.get(catId)?.name ?? catId}
                        </span>
                      ))}
                    </div>
                  )}
                </div>
              </div>
            ))}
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

      <Modal
        isOpen={modalOpen}
        onClose={() => setModalOpen(false)}
        title={editing ? `Edit Group — ${editing.name}` : 'Create Client Group'}
        maxWidth="660px"
        maxHeight="84vh"
        bodyClassName="modal-body-sticky"
      >
        <form
          className="modal-sticky-form"
          onSubmit={(e) => {
            e.preventDefault()
            if (name.trim()) save.mutate()
          }}
        >
          <div className="modal-scroll-area grp-modal-body">
            <div className="grp-modal-row">
              <div className="form-field" style={{ flex: 1, minWidth: 220 }}>
                <label htmlFor="grp-name">Group Name</label>
                <input
                  id="grp-name"
                  type="text"
                  className="form-input"
                  placeholder="e.g. Kids, IoT, Work, Guest"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  required
                />
              </div>

              <div className="form-field">
                <label>Badge Color</label>
                <div className="grp-color-picker">
                  {COLORS.map((c) => (
                    <button
                      key={c.id}
                      type="button"
                      title={c.label}
                      aria-label={c.label}
                      className={`grp-color-swatch grp-color-${c.id} ${color === c.id ? 'selected' : ''}`}
                      onClick={() => setColor(c.id)}
                    />
                  ))}
                </div>
              </div>
            </div>

            <div className="form-field">
              <label htmlFor="grp-desc">Description (optional)</label>
              <input
                id="grp-desc"
                type="text"
                className="form-input"
                placeholder="Short note about which devices belong here"
                value={description}
                onChange={(e) => setDescription(e.target.value)}
              />
            </div>

            <div className="grp-modal-tabs-bar">
              <div className="segmented-control grp-modal-tabs" role="tablist">
                <button
                  type="button"
                  role="tab"
                  aria-selected={modalTab === 'devices'}
                  className={`segment-btn ${modalTab === 'devices' ? 'active' : ''}`}
                  onClick={() => setModalTab('devices')}
                >
                  <Laptop size={13} />
                  <span>Member Devices</span>
                  <span className="grp-tab-count">{selectedClients.length}</span>
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={modalTab === 'categories'}
                  className={`segment-btn ${modalTab === 'categories' ? 'active' : ''}`}
                  onClick={() => setModalTab('categories')}
                >
                  <Layers size={13} />
                  <span>Content Categories</span>
                  <span className="grp-tab-count">{selectedCats.length}</span>
                </button>
              </div>

              {modalTab === 'devices' && clients.length > 0 && (
                <div className="imp-quick-actions">
                  <button
                    type="button"
                    className="imp-text-btn"
                    onClick={() => setSelectedClients(clients.map((c) => c.id))}
                    disabled={selectedClients.length === clients.length}
                  >
                    Select all
                  </button>
                  <span className="imp-dot-sep">·</span>
                  <button
                    type="button"
                    className="imp-text-btn"
                    onClick={() => setSelectedClients([])}
                    disabled={selectedClients.length === 0}
                  >
                    Clear
                  </button>
                </div>
              )}

              {modalTab === 'categories' && categories.length > 0 && (
                <div className="imp-quick-actions">
                  <button
                    type="button"
                    className="imp-text-btn"
                    onClick={() => setSelectedCats(categories.map((c) => c.id))}
                    disabled={selectedCats.length === categories.length}
                  >
                    Select all
                  </button>
                  <span className="imp-dot-sep">·</span>
                  <button
                    type="button"
                    className="imp-text-btn"
                    onClick={() => setSelectedCats([])}
                    disabled={selectedCats.length === 0}
                  >
                    Clear
                  </button>
                </div>
              )}
            </div>

            {modalTab === 'devices' ? (
              <div className="grp-tab-panel">
                {clients.length > 5 && (
                  <div className="search-input-wrapper">
                    <Search size={14} className="search-icon" />
                    <input
                      type="text"
                      className="search-input"
                      placeholder="Filter devices by name or IP…"
                      value={clientFilter}
                      onChange={(e) => setClientFilter(e.target.value)}
                    />
                    {clientFilter && (
                      <button
                        type="button"
                        className="clear-search-btn"
                        aria-label="Clear filter"
                        onClick={() => setClientFilter('')}
                      >
                        ×
                      </button>
                    )}
                  </div>
                )}
                {clients.length === 0 ? (
                  <p className="hint" style={{ margin: 0 }}>
                    No devices detected yet. You can add devices to this group later.
                  </p>
                ) : filteredModalClients.length === 0 ? (
                  <p className="hint" style={{ margin: 0 }}>
                    No devices match &ldquo;{clientFilter}&rdquo;.
                  </p>
                ) : (
                  <div className="grp-checklist">
                    {filteredModalClients.map((c) => (
                      <label key={c.id} className="grp-check-item">
                        <input
                          type="checkbox"
                          checked={selectedClients.includes(c.id)}
                          onChange={() => toggleItem(selectedClients, c.id, setSelectedClients)}
                        />
                        <span className={`inline-status-dot ${c.online ? 'online' : 'offline'}`} />
                        <span className="grp-check-name">{c.name}</span>
                        {c.ips[0] && c.ips[0] !== c.name && (
                          <code className="grp-check-ip">{c.ips[0]}</code>
                        )}
                      </label>
                    ))}
                  </div>
                )}
              </div>
            ) : (
              <div className="grp-tab-panel">
                <p className="hint" style={{ margin: 0 }}>
                  Always-on categories stay blocked 24/7 for every device in this group. For
                  time-window blocking, use <strong>Filtering → Schedules</strong>.
                </p>
                <div className="grp-cat-chips">
                  {categories.map((cat) => {
                    const active = selectedCats.includes(cat.id)
                    return (
                      <button
                        key={cat.id}
                        type="button"
                        className={`grp-cat-chip ${active ? 'active' : ''}`}
                        onClick={() => toggleItem(selectedCats, cat.id, setSelectedCats)}
                      >
                        <span>{cat.name}</span>
                      </button>
                    )
                  })}
                </div>
              </div>
            )}
          </div>

          <div className="modal-footer-sticky">
            <span className="modal-footer-meta">
              {selectedClients.length} {selectedClients.length === 1 ? 'device' : 'devices'} ·{' '}
              {selectedCats.length} {selectedCats.length === 1 ? 'category' : 'categories'}
            </span>
            <div className="modal-footer-actions">
              <button
                type="button"
                className="btn btn-secondary"
                onClick={() => setModalOpen(false)}
                disabled={save.isPending}
              >
                Cancel
              </button>
              <button
                type="submit"
                className="btn btn-primary"
                disabled={!name.trim() || save.isPending}
              >
                {save.isPending ? 'Saving…' : editing ? 'Save Changes' : 'Create Group'}
              </button>
            </div>
          </div>
        </form>
      </Modal>
    </div>
  )
}
