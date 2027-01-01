import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, LicenseStatus, Query, token } from '../api'
import { useToast } from '../components/Toast'
import { proExt } from '@pro-ext'
import Modal from '../components/Modal'
import Select from '../components/Select'
import DatePicker from '../components/DatePicker'
import Pagination, { usePageSize } from '../components/Pagination'
import DomainDebuggerModal from '../components/DomainDebuggerModal'
import QueryLogInsights from '../components/QueryLogInsights'
import { GhostTableRows } from '../components/Ghost'
import { copyToClipboard } from '../utils/clipboard'
import {
  Search,
  RefreshCw,
  Play,
  Pause,
  RotateCcw,
  Ban,
  CheckCircle,
  Sparkles,
  Zap,
  ArrowUpRight,
  Lock,
  ShieldBan,
  Trash2,
  Clock,
  Calendar,
  SearchCode,
  Copy,
  Check,
} from 'lucide-react'

const MAX_LIVE_BUFFER = 100

interface QueryLogProps {
  initialSearch?: string
  initialClient?: string
  license?: LicenseStatus
  proAvailable?: boolean
  readOnly?: boolean
  isClient?: boolean
  onOpenUpgrade?: () => void
}

function formatUpstream(raw: string): string {
  const s = raw.trim()
  if (s.startsWith('https://') || s.startsWith('http://')) {
    try {
      const u = new URL(s)
      return `${u.host} (DoH)`
    } catch {
      return s
    }
  }
  return s
}

function QueryStatusCell({ row }: { row: Query }) {
  const [open, setOpen] = useState(false)
  const [pos, setPos] = useState<{ top: number; left: number; openUp: boolean }>({
    top: 0,
    left: 0,
    openUp: false,
  })
  const triggerRef = useRef<HTMLSpanElement>(null)

  const isDoH = !!row.upstream && (row.upstream.startsWith('https://') || row.upstream.startsWith('http://'))
  const answers = row.answer
    ? row.answer
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean)
    : []

  const show = () => {
    const el = triggerRef.current
    if (!el) return
    const rect = el.getBoundingClientRect()
    const tipW = 260
    const estH = 140
    const openUp = window.innerHeight - rect.bottom < estH && rect.top > estH
    const left = Math.max(12, Math.min(rect.left + rect.width / 2 - tipW / 2, window.innerWidth - tipW - 12))
    setPos({
      top: openUp ? rect.top - 8 : rect.bottom + 8,
      left,
      openUp,
    })
    setOpen(true)
  }

  return (
    <div className="qstatus-cell">
      <span
        ref={triggerRef}
        tabIndex={0}
        className={`qstatus-pill ${row.blocked ? 'blocked' : row.cached ? 'cached' : 'forwarded'}`}
        onMouseEnter={show}
        onMouseLeave={() => setOpen(false)}
        onFocus={show}
        onBlur={() => setOpen(false)}
      >
        {row.blocked ? (
          <>
            <ShieldBan size={13} />
            <span>Blocked</span>
          </>
        ) : row.cached ? (
          <>
            <Zap size={13} />
            <span>Cached</span>
          </>
        ) : (
          <>
            <ArrowUpRight size={13} />
            <span>Forwarded</span>
            {isDoH && <Lock size={10} className="qstatus-doh-icon" />}
          </>
        )}
      </span>
      <span className="qstatus-latency">{row.ms.toFixed(1)} ms</span>

      {open &&
        createPortal(
          <div
            className="qstatus-tooltip"
            role="tooltip"
            style={{
              top: pos.top,
              left: pos.left,
              transform: pos.openUp ? 'translateY(-100%)' : undefined,
            }}
          >
            <div className="qstatus-tip-title">
              {row.blocked
                ? 'Blocked by DNS Filter'
                : row.cached
                  ? 'Served from Local Cache'
                  : 'Forwarded to Upstream DNS'}
            </div>

            <div className="qstatus-tip-rows">
              {row.blocked ? (
                <div className="qstatus-tip-row">
                  <span className="qstatus-tip-k">Response</span>
                  <span className="qstatus-tip-v">
                    <code>{row.answer || '0.0.0.0 (Sinkhole)'}</code>
                  </span>
                </div>
              ) : (
                <>
                  {!row.cached && row.upstream && (
                    <div className="qstatus-tip-row">
                      <span className="qstatus-tip-k">Upstream</span>
                      <span className="qstatus-tip-v">
                        <code>{formatUpstream(row.upstream)}</code>
                      </span>
                    </div>
                  )}
                  <div className="qstatus-tip-row">
                    <span className="qstatus-tip-k">Resolved</span>
                    <span className="qstatus-tip-v">
                      {answers.length > 0 ? (
                        <span className="qstatus-tip-ips">
                          {answers.map((a) => (
                            <code key={a}>{a}</code>
                          ))}
                        </span>
                      ) : (
                        <span className="qstatus-tip-muted">No IP records</span>
                      )}
                    </span>
                  </div>
                </>
              )}
              <div className="qstatus-tip-row">
                <span className="qstatus-tip-k">Latency</span>
                <span className="qstatus-tip-v">{row.ms.toFixed(1)} ms</span>
              </div>
            </div>
          </div>,
          document.body,
        )}
    </div>
  )
}

export default function QueryLog({ initialSearch, initialClient, license, proAvailable = proExt.proEnabled, readOnly = false, isClient = false, onOpenUpgrade }: QueryLogProps = {}) {
  const qc = useQueryClient()
  const toast = useToast()
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = usePageSize('query-log', 25)
  const [input, setInput] = useState(initialSearch ?? '')
  const [search, setSearch] = useState(initialSearch ?? '')
  const [status, setStatus] = useState<'' | '1' | '0'>('')
  const [clientFilter, setClientFilter] = useState(initialClient ?? '')
  const [live, setLive] = useState(true)
  const [fresh, setFresh] = useState<Query[]>([])
  const [explainRow, setExplainRow] = useState<{ domain: string; qtype: string } | null>(null)
  const [debugRow, setDebugRow] = useState<{ domain: string; qtype: string; client?: string } | null>(null)
  const [manageOpen, setManageOpen] = useState(false)
  const [retainDays, setRetainDays] = useState(30)
  const [pruneNow, setPruneNow] = useState(true)
  const [beforeDate, setBeforeDate] = useState('')
  const [confirmAll, setConfirmAll] = useState(false)
  const [copiedKey, setCopiedKey] = useState<string | null>(null)

  const copyDomain = async (rowKey: string, domain: string) => {
    const ok = await copyToClipboard(domain)
    if (ok) {
      setCopiedKey(rowKey)
      setTimeout(() => setCopiedKey((cur) => (cur === rowKey ? null : cur)), 1600)
      toast.success(`Copied ${domain} to clipboard`)
    } else {
      toast.error(`Could not copy ${domain}`)
    }
  }

  // Search on the server, after a short pause in typing.
  useEffect(() => {
    const t = setTimeout(() => {
      setSearch(input.trim())
      setPage(1)
    }, 300)
    return () => clearTimeout(t)
  }, [input])

  useEffect(() => {
    if (initialSearch !== undefined) {
      setInput(initialSearch)
      setSearch(initialSearch)
      setPage(1)
    }
  }, [initialSearch])

  useEffect(() => {
    if (initialClient !== undefined) {
      setClientFilter(initialClient)
      setFresh([])
      setPage(1)
    }
  }, [initialClient])

  const clients = useQuery({ queryKey: ['clients'], queryFn: api.clients, retry: false, enabled: !isClient }) // admin / read-only portal
  const intelAccess = useQuery({
    queryKey: ['intel-summary-access'],
    queryFn: () => api.intelSummary(24),
    enabled: proAvailable && !!license?.licensed && (isClient || readOnly),
    staleTime: 60_000,
    retry: false,
  })
  const canExplainAI =
    !isClient && !readOnly
      ? true
      : !!license?.licensed && !!intelAccess.data?.ai_explain_allowed
  const clientByIP = Object.fromEntries(
    clients.data?.flatMap((c) => c.ips.map((ip) => [ip, c])) ?? []
  )
  const names: Record<string, string> = Object.fromEntries(
    clients.data?.flatMap((c) => c.ips.map((ip) => [ip, c.name])) ?? []
  )
  const ipToClientId: Record<string, string> = Object.fromEntries(
    clients.data?.flatMap((c) => c.ips.map((ip) => [ip, c.id])) ?? []
  )

  // If clientFilter was passed as a display name (e.g. from Dashboard) or IP, normalize to the matching client ID.
  useEffect(() => {
    if (!clientFilter || !clients.data?.length) return
    const exactId = clients.data.some((c) => c.id === clientFilter)
    if (exactId) return
    const lower = clientFilter.toLowerCase()
    const match = clients.data.find(
      (c) => c.name.toLowerCase() === lower || c.ips.includes(clientFilter)
    )
    if (match) {
      setClientFilter(match.id)
    }
  }, [clientFilter, clients.data])

  const data = useQuery({
    queryKey: ['queries', page, pageSize, search, status, clientFilter],
    queryFn: () =>
      api.queries({
        page,
        limit: pageSize,
        search,
        blocked: status,
        client: clientFilter || undefined,
      }),
    placeholderData: keepPreviousData,
  })

  const portalClients = clients.isSuccess
  const admin = clients.isSuccess && !readOnly

  const retentionQ = useQuery({
    queryKey: ['query-retention'],
    queryFn: api.queryRetention,
    enabled: admin,
  })

  useEffect(() => {
    if (retentionQ.data?.retain_days) {
      setRetainDays(retentionQ.data.retain_days)
    }
  }, [retentionQ.data?.retain_days])

  const invalidateAfterPrune = () => {
    setFresh([])
    setPage(1)
    qc.invalidateQueries({ queryKey: ['queries'] })
    qc.invalidateQueries({ queryKey: ['query-breakdown'] })
    qc.invalidateQueries({ queryKey: ['summary'] })
    qc.invalidateQueries({ queryKey: ['timeline'] })
    qc.invalidateQueries({ queryKey: ['top'] })
    qc.invalidateQueries({ queryKey: ['clients-stats'] })
  }

  const saveRetention = useMutation({
    mutationFn: () => api.setQueryRetention(retainDays, pruneNow),
    onSuccess: (res) => {
      qc.setQueryData(['query-retention'], res)
      if (pruneNow) {
        invalidateAfterPrune()
      }
      const extra =
        pruneNow && typeof res.deleted === 'number'
          ? ` (${res.deleted.toLocaleString()} older entries pruned)`
          : ''
      toast.success(`Log retention saved: ${res.retain_days} day${res.retain_days === 1 ? '' : 's'}${extra}`)
    },
    onError: (err: Error) => {
      toast.error(err.message || 'Failed to save retention policy')
    },
  })

  const clearLogs = useMutation({
    mutationFn: (opts: {
      scope?: 'all'
      older_than_days?: number
      older_than_hours?: number
      before?: string
      label: string
    }) => api.clearQueries(opts),
    onSuccess: (res, vars) => {
      invalidateAfterPrune()
      setConfirmAll(false)
      toast.success(`Cleared ${res.deleted.toLocaleString()} query log ${res.deleted === 1 ? 'entry' : 'entries'} (${vars.label})`)
    },
    onError: (err: Error) => {
      toast.error(err.message || 'Failed to clear query logs')
    },
  })

  const clearRow = async (domain: string) => {
    try {
      const r = await api.clearHost(domain)
      toast.success(
        `Purged ${r.removed} cached ${r.removed === 1 ? 'record' : 'records'} for ${domain}`
      )
      qc.invalidateQueries({ queryKey: ['cache'] })
    } catch (e) {
      toast.error((e as Error).message)
    }
  }

  const ruleMutation = useMutation({
    mutationFn: (r: { domain: string; kind: 'allow' | 'deny' }) =>
      api.addRule({ domain: r.domain, kind: r.kind, scope: admin ? 'all' : 'self' }),
    onSuccess: (_, vars) => {
      toast.success(
        vars.kind === 'deny'
          ? `Rule added: Blocked ${vars.domain}`
          : `Rule added: Allowed ${vars.domain}`
      )
      qc.invalidateQueries({ queryKey: ['rules'] })
      qc.invalidateQueries({ queryKey: ['summary'] })
    },
    onError: (err: Error) => {
      toast.error(err.message || 'Failed to update rule')
    },
  })

  // Resolve the selected client's IPs so live SSE streaming stays accurate while filtered by client.
  const selectedClient = clients.data?.find(
    (c) =>
      c.id === clientFilter ||
      c.name.toLowerCase() === clientFilter.toLowerCase() ||
      c.ips.includes(clientFilter)
  )
  const allowedStreamIPs = clientFilter
    ? new Set(selectedClient ? selectedClient.ips : [clientFilter])
    : null
  const allowedStreamKey = allowedStreamIPs ? [...allowedStreamIPs].sort().join(',') : ''

  // Build dropdown options from known clients (+ raw value if filtering by an unlisted IP).
  const clientOptions = (clients.data ?? []).map((c) => {
    let label = c.name
    if (c.ips.length === 1 && c.ips[0] !== c.name) {
      label = `${c.name} (${c.ips[0]})`
    } else if (c.ips.length > 1) {
      label = `${c.name} (${c.ips.length} IPs)`
    }
    return { value: c.id, label }
  })
  if (clientFilter && !clientOptions.some((o) => o.value === clientFilter)) {
    clientOptions.unshift({ value: clientFilter, label: clientFilter })
  }

  // Pause live SSE stream whenever the browser tab is hidden so background tabs use zero battery/radio.
  const [tabVisible, setTabVisible] = useState<boolean>(() =>
    typeof document === 'undefined' ? true : !document.hidden
  )
  useEffect(() => {
    const onVis = () => {
      const vis = !document.hidden
      setTabVisible(vis)
      if (vis) {
        qc.invalidateQueries({ queryKey: ['queries'] })
      }
    }
    document.addEventListener('visibilitychange', onVis)
    return () => document.removeEventListener('visibilitychange', onVis)
  }, [qc])

  // New queries stream in on page 1 when visible and no text/status filter is active.
  const streaming = live && tabVisible && page === 1 && !search && !status
  useEffect(() => {
    setFresh([])
  }, [data.dataUpdatedAt, clientFilter])

  useEffect(() => {
    if (!streaming) return
    const allowed = clientFilter ? new Set(allowedStreamKey ? allowedStreamKey.split(',') : []) : null
    const es = new EventSource(
      '/api/stream' + (token() ? `?token=${encodeURIComponent(token())}` : '')
    )
    // Batch incoming DNS events every 400ms so bursts don't re-render React on every packet.
    let pending: Query[] = []
    let timer: ReturnType<typeof setTimeout> | null = null
    const flush = () => {
      timer = null
      if (!pending.length) return
      const batch = pending
      pending = []
      setFresh((r) => [...batch, ...r].slice(0, MAX_LIVE_BUFFER))
    }
    es.onmessage = (e) => {
      const q = JSON.parse(e.data) as Query
      if (allowed && !allowed.has(q.client)) return
      pending.unshift(q)
      if (pending.length > MAX_LIVE_BUFFER) pending.length = MAX_LIVE_BUFFER
      if (!timer) {
        timer = setTimeout(flush, 400)
      }
    }
    return () => {
      if (timer) clearTimeout(timer)
      es.close()
    }
  }, [streaming, clientFilter, allowedStreamKey])

  const loaded = data.data?.rows ?? []
  const rows = (streaming ? [...fresh, ...loaded] : loaded).slice(0, pageSize)
  const total = data.data?.total ?? 0
  const capped = data.data?.capped ?? false

  return (
    <div className="qlog-page">
      <QueryLogInsights
        search={search}
        status={status}
        clientFilter={clientFilter}
        clientLabel={selectedClient?.name ?? (clientFilter || undefined)}
        onToggleStatus={(next) => {
          setStatus(next)
          setPage(1)
        }}
      />
      <section className="panel query-log-panel">
      <div className="panel-header">
        <div className="panel-title-group">
          <h2>Query Inspection Log</h2>
          <p className="panel-subtitle">Real-time and historic DNS traffic inspection</p>
        </div>

        <div className="log-status-badge">
          {streaming ? (
            <span className="live-indicator">
              <span className="live-dot" />
              <span>Streaming Live</span>
            </span>
          ) : (
            <span className="static-indicator">
              <span className="static-dot" />
              <span>Snapshot View</span>
            </span>
          )}
        </div>
      </div>

      <div className="table-toolbar">
        <div className="search-input-wrapper">
          <Search size={15} className="search-icon" />
          <input
            type="text"
            className="search-input"
            placeholder="Search domain or hostname…"
            value={input}
            onChange={(e) => setInput(e.target.value)}
          />
          {input && (
            <button
              type="button"
              className="clear-search-btn"
              aria-label="Clear search"
              onClick={() => setInput('')}
            >
              ×
            </button>
          )}
        </div>

        {portalClients && (
          <Select
            ariaLabel="Client Filter"
            className="client-filter-select"
            value={clientFilter}
            onChange={(v) => {
              setClientFilter(v)
              setFresh([])
              setPage(1)
            }}
            options={[
              { value: '', label: 'All Clients' },
              ...clientOptions,
            ]}
          />
        )}

        <Select
          ariaLabel="Result Filter"
          value={status}
          onChange={(v) => {
            setStatus(v as '' | '1' | '0')
            setPage(1)
          }}
          options={[
            { value: '', label: 'All Results' },
            { value: '1', label: 'Blocked Only' },
            { value: '0', label: 'Allowed Only' },
          ]}
        />

        <button
          className={`btn ${live ? 'btn-secondary' : 'btn-primary'}`}
          onClick={() => setLive(!live)}
          disabled={page !== 1 || !!search || !!status}
          title={
            page !== 1 || !!search || !!status
              ? 'Live streaming only runs on page 1 with no filters'
              : undefined
          }
        >
          {live ? <Pause size={14} /> : <Play size={14} />}
          <span>{live ? 'Pause Stream' : 'Resume Stream'}</span>
        </button>

      <button
          className="btn btn-ghost"
          onClick={() => {
            setFresh([])
            data.refetch()
            qc.invalidateQueries({ queryKey: ['query-breakdown'] })
            toast.info('Query log refreshed')
          }}
          title="Refresh queries"
        >
          <RefreshCw size={14} className={data.isFetching ? 'spin' : ''} />
          <span>Refresh</span>
        </button>

        {admin && (
          <button
            className="btn btn-ghost"
            onClick={() => {
              setConfirmAll(false)
              setManageOpen(true)
            }}
            title="Configure log retention or clear query history"
          >
            <Trash2 size={14} />
            <span>Manage Logs</span>
          </button>
        )}
      </div>

      <div className="table-responsive">
        <table className="modern-table fixed-table">
          <thead>
            <tr>
              <th className="col-fluid">Domain</th>
              {!isClient && <th className="col-client">Client</th>}
              <th className="col-qtype">Type</th>
              <th className="col-status">Status</th>
              <th className="col-time">Time</th>
              <th className="col-actions-3 text-right">Actions</th>
            </tr>
          </thead>
          <tbody>
            {data.isPending && !rows.length && (
              <GhostTableRows
                rows={8}
                columns={[
                  { width: '76%', className: 'col-fluid' },
                  ...(!isClient ? [{ width: 92, className: 'col-client' }] : []),
                  { width: 42, className: 'col-qtype' },
                  { width: 76, className: 'col-status' },
                  { width: 64, className: 'col-time' },
                  { width: 72, align: 'right', className: 'col-actions-3' },
                ]}
              />
            )}
            {rows.map((r, i) => {
              const rowKey = `${r.time}-${r.domain}-${i}`
              const isCopied = copiedKey === rowKey
              return (
              <tr key={rowKey} className={r.blocked ? 'row-blocked' : ''}>
                <td className="domain cell-domain col-fluid" title={r.domain}>
                  <div className="qlog-domain-wrap">
                    <code>{r.domain}</code>
                    <button
                      type="button"
                      className={`qlog-domain-copy ${isCopied ? 'copied' : ''}`}
                      title={isCopied ? 'Copied!' : `Copy ${r.domain}`}
                      aria-label={`Copy ${r.domain}`}
                      onClick={() => copyDomain(rowKey, r.domain)}
                    >
                      {isCopied ? <Check size={13} /> : <Copy size={13} />}
                    </button>
                  </div>
                </td>
                {!isClient && (
                <td className="cell-client col-client">
                  {portalClients ? (
                    (() => {
                      const cl = clientByIP[r.client]
                      const targetVal = ipToClientId[r.client] ?? r.client
                      const isActive = clientFilter === targetVal || clientFilter === r.client
                      const label = names[r.client] ?? r.client
                      const metaParts = [r.client, cl?.vendor, cl?.mac].filter(Boolean).join(' · ')
                      return (
                        <button
                          type="button"
                          className={`client-pill clickable ${isActive ? 'active' : ''}`}
                          title={
                            isActive
                              ? `Showing ${label} (${metaParts}) — click to show all clients`
                              : `Filter logs by ${label} (${metaParts})`
                          }
                          onClick={() => {
                            setClientFilter(isActive ? '' : targetVal)
                            setFresh([])
                            setPage(1)
                          }}
                        >
                          <span>{label}</span>
                          {cl?.vendor && cl.vendor !== 'Private MAC' && (
                            <span className="client-pill-vendor">{cl.vendor}</span>
                          )}
                        </button>
                      )
                    })()
                  ) : (
                    <span className="client-pill">{names[r.client] ?? r.client}</span>
                  )}
                </td>
                )}
                <td className="col-qtype">
                  <span className="qtype-badge">{r.qtype}</span>
                </td>
                <td className="col-status">
                  <QueryStatusCell row={r} />
                </td>
                <td className="cell-time col-time">{new Date(r.time).toLocaleTimeString()}</td>
                <td className="col-actions-3 text-right">
                  <div className="qlog-actions">
                    <button
                      type="button"
                      className="qaction-btn debug"
                      title="Trace why this domain was blocked or allowed"
                      aria-label={`Trace ${r.domain}`}
                      onClick={() =>
                        setDebugRow({
                          domain: r.domain,
                          qtype: r.qtype,
                          client: ipToClientId[r.client] || r.client || undefined,
                        })
                      }
                    >
                      <SearchCode size={14} />
                    </button>
                    {proAvailable && proExt.DomainExplainModal && canExplainAI && (
                      <button
                        type="button"
                        className="qaction-btn explain"
                        title={license?.licensed ? 'Explain this domain with AI' : 'AI Domain Explainer (BlockerD Pro)'}
                        aria-label={`Explain ${r.domain} with AI`}
                        onClick={() => setExplainRow({ domain: r.domain, qtype: r.qtype })}
                      >
                        <Sparkles size={14} />
                      </button>
                    )}
                    {!readOnly && (
                      r.blocked ? (
                        <button
                          type="button"
                          className="qaction-btn allow"
                          title="Allow this domain"
                          aria-label={`Allow ${r.domain}`}
                          disabled={ruleMutation.isPending}
                          onClick={() => ruleMutation.mutate({ domain: r.domain, kind: 'allow' })}
                        >
                          <CheckCircle size={14} />
                        </button>
                      ) : (
                        <button
                          type="button"
                          className="qaction-btn block"
                          title="Block this domain"
                          aria-label={`Block ${r.domain}`}
                          disabled={ruleMutation.isPending}
                          onClick={() => ruleMutation.mutate({ domain: r.domain, kind: 'deny' })}
                        >
                          <Ban size={14} />
                        </button>
                      )
                    )}
                    {admin &&
                      (!r.blocked ? (
                        <button
                          type="button"
                          className="qaction-btn purge"
                          title="Purge cached DNS record for this host"
                          aria-label={`Purge cache for ${r.domain}`}
                          onClick={() => clearRow(r.domain)}
                        >
                          <RotateCcw size={14} />
                        </button>
                      ) : (
                        <span className="qaction-spacer" aria-hidden="true" />
                      ))}
                  </div>
                </td>
              </tr>
              )
            })}
          </tbody>
        </table>
      </div>

      {!rows.length && !(data.isPending && !data.data) && (
        <div className="empty-state">
          <p className="empty">{data.isFetching ? 'Loading queries…' : 'No queries match your search filter.'}</p>
        </div>
      )}

      <Pagination
        page={page}
        pageSize={pageSize}
        total={total}
        itemCount={loaded.length}
        capped={capped}
        onPageChange={setPage}
        onPageSizeChange={(next) => {
          setPageSize(next)
          setPage(1)
        }}
      />

      {proAvailable && proExt.DomainExplainModal && (
        <proExt.DomainExplainModal
          domain={explainRow?.domain ?? null}
          qtype={explainRow?.qtype}
          onClose={() => setExplainRow(null)}
          license={license}
          admin={admin}
          onOpenUpgrade={() => onOpenUpgrade?.()}
        />
      )}

      <DomainDebuggerModal
        target={debugRow}
        readOnly={readOnly}
        admin={admin}
        onClose={() => setDebugRow(null)}
      />

      <Modal
        isOpen={manageOpen}
        onClose={() => {
          setManageOpen(false)
          setConfirmAll(false)
        }}
        title="Manage Query Logs"
        maxWidth="520px"
      >
        <div className="log-manage-body">
          <div className="log-manage-section">
            <div className="log-manage-heading">
              <Clock size={15} />
              <span>Automatic Retention</span>
            </div>
            <p className="log-manage-desc">
              BlockerD automatically prunes query logs and threat events older than this window every 6 hours.
            </p>
            <div className="log-manage-row">
              <Select
                ariaLabel="Log retention period"
                value={String(retainDays)}
                onChange={(v) => setRetainDays(Number(v))}
                disabled={saveRetention.isPending}
                options={[
                  { value: '1', label: '1 day (24 hours)' },
                  { value: '7', label: '7 days (1 week)' },
                  { value: '14', label: '14 days (2 weeks)' },
                  { value: '30', label: '30 days (1 month)' },
                  { value: '90', label: '90 days (3 months)' },
                  { value: '180', label: '180 days (6 months)' },
                  { value: '365', label: '365 days (1 year)' },
                ]}
              />
              <button
                type="button"
                className="btn btn-primary"
                disabled={saveRetention.isPending}
                onClick={() => saveRetention.mutate()}
              >
                {saveRetention.isPending ? 'Saving…' : 'Save policy'}
              </button>
            </div>
            <label className="checkbox-row">
              <input
                type="checkbox"
                checked={pruneNow}
                onChange={(e) => setPruneNow(e.target.checked)}
              />
              <span>Prune logs older than {retainDays} day{retainDays === 1 ? '' : 's'} immediately</span>
            </label>
          </div>

          <div className="log-manage-section">
            <div className="log-manage-heading">
              <Calendar size={15} />
              <span>Clear Logs by Age or Date</span>
            </div>
            <p className="log-manage-desc">
              Remove older query history immediately while keeping recent entries intact.
            </p>
            <div className="log-manage-presets">
              <button
                type="button"
                className="btn btn-secondary btn-sm"
                disabled={clearLogs.isPending}
                onClick={() => clearLogs.mutate({ older_than_hours: 24, label: 'older than 24h' })}
              >
                Older than 24 hours
              </button>
              <button
                type="button"
                className="btn btn-secondary btn-sm"
                disabled={clearLogs.isPending}
                onClick={() => clearLogs.mutate({ older_than_days: 7, label: 'older than 1 week' })}
              >
                Older than 1 week
              </button>
              <button
                type="button"
                className="btn btn-secondary btn-sm"
                disabled={clearLogs.isPending}
                onClick={() => clearLogs.mutate({ older_than_days: 30, label: 'older than 1 month' })}
              >
                Older than 1 month
              </button>
            </div>

            <div className="log-manage-row" style={{ marginTop: 10 }}>
              <DatePicker
                value={beforeDate}
                onChange={setBeforeDate}
                placeholder="Pick a cutoff date…"
                disabled={clearLogs.isPending}
              />
              <button
                type="button"
                className="btn btn-secondary"
                disabled={clearLogs.isPending || !beforeDate}
                onClick={() => clearLogs.mutate({ before: beforeDate, label: `before ${beforeDate}` })}
              >
                Clear before date
              </button>
            </div>
          </div>

          <div className="log-manage-section log-manage-danger">
            <div className="log-manage-heading">
              <Trash2 size={15} />
              <span>Clear All Query Logs</span>
            </div>
            <p className="log-manage-desc">
              Permanently wipe the entire query log history and reset dashboard counters. Blocklists, custom rules, clients, and Local DNS records are unaffected.
            </p>
            {!confirmAll ? (
              <button
                type="button"
                className="btn btn-danger-outline btn-sm"
                disabled={clearLogs.isPending}
                onClick={() => setConfirmAll(true)}
              >
                <Trash2 size={14} />
                <span>Clear all logs…</span>
              </button>
            ) : (
              <div className="confirm-inline">
                <button
                  type="button"
                  className="btn btn-danger btn-sm"
                  disabled={clearLogs.isPending}
                  onClick={() => clearLogs.mutate({ scope: 'all', label: 'all logs' })}
                >
                  {clearLogs.isPending ? 'Clearing…' : 'Yes, delete all logs'}
                </button>
                <button
                  type="button"
                  className="btn btn-ghost btn-sm"
                  disabled={clearLogs.isPending}
                  onClick={() => setConfirmAll(false)}
                >
                  Cancel
                </button>
              </div>
            )}
          </div>
        </div>
      </Modal>
    </section>
    </div>
  )
}
