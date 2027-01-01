import { useEffect, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../api'
import { useToast } from '../components/Toast'
import Modal from '../components/Modal'
import Select from '../components/Select'
import Pagination, { usePageSize } from '../components/Pagination'
import { GhostKpiFooter, GhostKpiValue, GhostTableRows } from '../components/Ghost'
import {
  Database,
  Trash2,
  Globe,
  AlertTriangle,
  Zap,
  Clock,
  Layers,
  Search,
  RefreshCw,
  RotateCcw,
  ChevronUp,
} from 'lucide-react'

const CACHE_OVERVIEW_STORAGE_KEY = 'blockerd.cache.overviewOpen'

function formatTTL(sec: number): string {
  if (sec <= 0) return 'Stale'
  if (sec < 60) return `${sec}s`
  const m = Math.floor(sec / 60)
  const s = sec % 60
  if (m < 60) return s > 0 ? `${m}m ${s}s` : `${m}m`
  const h = Math.floor(m / 60)
  const remM = m % 60
  return remM > 0 ? `${h}h ${remM}m` : `${h}h`
}

// Live DNS Resolver Cache Inspector & eviction controls.
export default function CachePanel({ readOnly = false }: { readOnly?: boolean }) {
  const qc = useQueryClient()
  const toast = useToast()

  // Purge host form
  const [host, setHost] = useState('')
  const [sub, setSub] = useState(false)
  const [confirmFlush, setConfirmFlush] = useState(false)
  const [overviewOpen, setOverviewOpen] = useState<boolean>(() => {
    try {
      const saved = localStorage.getItem(CACHE_OVERVIEW_STORAGE_KEY)
      return saved === null ? true : saved === '1'
    } catch {
      return true
    }
  })
  const toggleOverview = () => {
    setOverviewOpen((prev) => {
      const next = !prev
      try {
        localStorage.setItem(CACHE_OVERVIEW_STORAGE_KEY, next ? '1' : '0')
      } catch {
        // ignore storage errors
      }
      return next
    })
  }

  // Live cache browser filters & pagination
  const [searchInput, setSearchInput] = useState('')
  const [search, setSearch] = useState('')
  const [typeFilter, setTypeFilter] = useState('ALL')
  const [sortBy, setSortBy] = useState<'hits' | 'ttl_asc' | 'ttl_desc' | 'domain'>('hits')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = usePageSize('dns-cache', 25)

  useEffect(() => {
    const t = setTimeout(() => {
      setSearch(searchInput.trim())
      setPage(1)
    }, 220)
    return () => clearTimeout(t)
  }, [searchInput])

  const info = useQuery({
    queryKey: ['cache', search, typeFilter, sortBy, page, pageSize],
    queryFn: () =>
      api.cacheInfo({
        search: search || undefined,
        type: typeFilter,
        sort: sortBy,
        page,
        limit: pageSize,
      }),
    placeholderData: keepPreviousData,
    refetchInterval: 10000,
  })

  const done = (n: number, what: string) => {
    toast.success(`Removed ${n.toLocaleString()} cached ${n === 1 ? 'answer' : 'answers'} ${what}.`)
    qc.invalidateQueries({ queryKey: ['cache'] })
    qc.invalidateQueries({ queryKey: ['summary'] })
  }

  const flush = useMutation({
    mutationFn: api.flushCache,
    onSuccess: (r) => {
      setConfirmFlush(false)
      setPage(1)
      done(r.removed, 'from the entire cache')
    },
    onError: (err: Error) => {
      toast.error(err.message || 'Failed to flush cache')
    },
  })

  const clear = useMutation({
    mutationFn: (opts: { domain: string; type?: string; subdomains?: boolean; label?: string }) =>
      api.clearHost(opts.domain, { type: opts.type, subdomains: opts.subdomains }),
    onSuccess: (r, vars) => {
      done(
        r.removed,
        vars.label ?? `for ${vars.domain}${vars.subdomains ? ' and its subdomains' : ''}`,
      )
      if (!vars.type) setHost('')
    },
    onError: (err: Error) => {
      toast.error(err.message || 'Failed to clear host')
    },
  })

  const stats = info.data?.stats
  const rows = info.data?.rows ?? []
  const total = info.data?.total ?? 0
  const capacity = stats?.capacity || 50000
  const entries = stats?.entries ?? info.data?.entries ?? 0
  const utilPct = capacity > 0 ? Math.min(100, (entries / capacity) * 100) : 0
  const totalLookups = (stats?.hits ?? 0) + (stats?.misses ?? 0)
  const hitRate = totalLookups > 0 ? ((stats?.hits ?? 0) / totalLookups) * 100 : 0

  // Top 3 record types for summary display.
  const topTypes = Object.entries(stats?.by_type ?? {})
    .sort((a, b) => b[1] - a[1])
    .slice(0, 3)

  return (
    <div className="cache-page">
      {/* Unified Cache Overview KPI Panel */}
      <section className={`panel overview-panel ${overviewOpen ? '' : 'collapsed'}`}>
        <div className="qlog-insights-header">
          <div className="qlog-insights-title-wrap">
            <div className="qlog-insights-icon">
              <Database size={15} />
            </div>
            <h3>Cache Overview</h3>
            <span className="qlog-insights-meta">
              {entries.toLocaleString()} entries ·{' '}
              {totalLookups > 0 ? `${hitRate.toFixed(1)}% hit rate` : 'Warming up'}
            </span>
          </div>

          <div className="qlog-insights-controls">
            <button
              type="button"
              className="btn btn-ghost btn-sm qlog-insights-toggle"
              disabled={info.isFetching}
              onClick={() => info.refetch()}
            >
              <RefreshCw size={13} className={info.isFetching ? 'spin' : ''} />
              <span>Refresh</span>
            </button>
            <button
              type="button"
              className="btn btn-ghost btn-sm qlog-insights-toggle"
              onClick={toggleOverview}
              aria-expanded={overviewOpen}
            >
              <ChevronUp size={14} className={`collapse-chevron ${overviewOpen ? '' : 'rotated'}`} />
              <span>{overviewOpen ? 'Hide' : 'Show'}</span>
            </button>
          </div>
        </div>

        <div
          className={`panel-collapse-body ${overviewOpen ? '' : 'is-collapsed'}`}
          aria-hidden={!overviewOpen}
        >
          <div className="panel-collapse-inner">
            <div className="cache-kpi-grid">
              <div className="kpi-card">
                <div className="kpi-header">
                  <span className="kpi-title">Cached Entries</span>
                  <span className="kpi-icon kpi-icon-rules">
                    <Database size={16} />
                  </span>
                </div>
                {info.isPending && !info.data ? (
                  <>
                    <GhostKpiValue width={82} />
                    <GhostKpiFooter width={130} />
                  </>
                ) : (
                  <>
                    <div className="kpi-value">{entries.toLocaleString()}</div>
                    <div className="kpi-footer">
                      <span className="kpi-subtext">
                        {utilPct.toFixed(1)}% of {capacity.toLocaleString()} max
                      </span>
                      <div className="mini-progress-bar">
                        <div className="mini-progress-fill fill-allow" style={{ width: `${Math.max(entries > 0 ? 3 : 0, utilPct)}%` }} />
                      </div>
                    </div>
                  </>
                )}
              </div>

              <div className="kpi-card kpi-card-allow">
                <div className="kpi-header">
                  <span className="kpi-title">Cache Hit Rate</span>
                  <span className="kpi-icon kpi-icon-cache">
                    <Zap size={16} />
                  </span>
                </div>
                {info.isPending && !info.data ? (
                  <>
                    <GhostKpiValue width={76} />
                    <GhostKpiFooter width={120} />
                  </>
                ) : (
                  <>
                    <div className="kpi-value text-allow">
                      {totalLookups > 0 ? `${hitRate.toFixed(1)}%` : '–'}
                    </div>
                    <div className="kpi-footer">
                      <span className="badge badge-allow">
                        {(stats?.hits ?? 0).toLocaleString()} hits
                      </span>
                      <span className="kpi-subtext">
                        {(stats?.misses ?? 0).toLocaleString()} misses
                      </span>
                    </div>
                  </>
                )}
              </div>

              <div className="kpi-card">
                <div className="kpi-header">
                  <span className="kpi-title">Cache Freshness</span>
                  <span className="kpi-icon kpi-icon-allow">
                    <Clock size={16} />
                  </span>
                </div>
                {info.isPending && !info.data ? (
                  <>
                    <GhostKpiValue width={78} />
                    <GhostKpiFooter width={116} />
                  </>
                ) : (
                  <>
                    <div className="kpi-value">{(stats?.fresh ?? 0).toLocaleString()}</div>
                    <div className="kpi-footer">
                      <span className="kpi-subtext">
                        {stats?.prefetch ?? 0} prefetch · {stats?.stale ?? 0} stale
                      </span>
                    </div>
                  </>
                )}
              </div>

              <div className="kpi-card">
                <div className="kpi-header">
                  <span className="kpi-title">Answer Types</span>
                  <span className="kpi-icon kpi-icon-neutral">
                    <Layers size={16} />
                  </span>
                </div>
                {info.isPending && !info.data ? (
                  <>
                    <GhostKpiValue width={80} />
                    <GhostKpiFooter width={136} />
                  </>
                ) : (
                  <>
                    <div className="kpi-value">{(stats?.positive ?? 0).toLocaleString()}</div>
                    <div className="kpi-footer">
                      <span className="kpi-subtext">
                        {stats?.negative ?? 0} negative ·{' '}
                        {topTypes.length > 0
                          ? topTypes.map(([k, v]) => `${k} ${v}`).join(' · ')
                          : 'Warming up'}
                      </span>
                    </div>
                  </>
                )}
              </div>
            </div>
          </div>
        </div>
      </section>

      {/* Main Inspector & Controls Panel */}
      <section className="panel cache-panel">
        <div className="panel-header">
          <div className="panel-title-group">
            <div className="panel-icon-badge">
              <Database size={18} />
            </div>
            <div>
              <h2>DNS Resolver Cache</h2>
              <p className="panel-subtitle">
                Top cache-hit domains, live TTLs, and instant host or full-cache eviction
              </p>
            </div>
          </div>
          <button
            type="button"
            className="btn btn-sm btn-secondary"
            disabled={info.isFetching}
            onClick={() => info.refetch()}
          >
            <RefreshCw size={14} className={info.isFetching ? 'spin' : ''} />
            <span>Refresh</span>
          </button>
        </div>

        {/* Eviction Controls */}
        {!readOnly && (
          <div className="cache-action-row">
            <div className="search-input-wrapper" style={{ flex: '1 1 260px' }}>
              <Globe size={15} className="search-icon" />
              <input
                type="text"
                className="search-input"
                placeholder="Host to purge (e.g. example.com)"
                value={host}
                onChange={(e) => setHost(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && host.trim() && !clear.isPending) {
                    clear.mutate({ domain: host.trim(), subdomains: sub })
                  }
                }}
              />
              {host && (
                <button
                  type="button"
                  className="clear-search-btn"
                  aria-label="Clear host"
                  onClick={() => setHost('')}
                >
                  ×
                </button>
              )}
            </div>

            <label className="checkbox-chip">
              <input
                type="checkbox"
                checked={sub}
                onChange={(e) => setSub(e.target.checked)}
              />
              <span>Include subdomains</span>
            </label>

            <button
              className="btn btn-secondary"
              disabled={!host.trim() || clear.isPending}
              onClick={() => clear.mutate({ domain: host.trim(), subdomains: sub })}
            >
              {clear.isPending ? 'Clearing…' : 'Purge host'}
            </button>

            <button
              className="btn btn-danger-outline"
              onClick={() => setConfirmFlush(true)}
              disabled={flush.isPending || entries === 0}
            >
              <Trash2 size={15} />
              Flush all cache
            </button>
          </div>
        )}

        {/* Live Cached Domains Explorer */}
        <div style={{ marginTop: 18 }}>
          <div className="table-toolbar">
            <div className="rules-toolbar-title">
              <span>{sortBy === 'hits' ? 'Top Cached Domains' : 'Cached Records'}</span>
              <span className="rules-toolbar-count">
                {total === entries
                  ? entries.toLocaleString()
                  : `${total.toLocaleString()} of ${entries.toLocaleString()}`}
              </span>
            </div>

            <div className="rules-toolbar-controls">
              <div className="search-input-wrapper">
                <Search size={14} className="search-icon" />
                <input
                  type="text"
                  className="search-input"
                  placeholder="Filter domain or IP…"
                  value={searchInput}
                  onChange={(e) => setSearchInput(e.target.value)}
                />
                {searchInput && (
                  <button
                    type="button"
                    className="clear-search-btn"
                    aria-label="Clear filter"
                    onClick={() => setSearchInput('')}
                  >
                    ×
                  </button>
                )}
              </div>

              <Select
                ariaLabel="Filter by record type"
                value={typeFilter}
                onChange={(v) => {
                  setTypeFilter(v)
                  setPage(1)
                }}
                options={[
                  { value: 'ALL', label: 'All Types' },
                  { value: 'A', label: 'A (IPv4)' },
                  { value: 'AAAA', label: 'AAAA (IPv6)' },
                  { value: 'HTTPS', label: 'HTTPS' },
                  { value: 'CNAME', label: 'CNAME' },
                  { value: 'TXT', label: 'TXT' },
                  { value: 'PTR', label: 'PTR' },
                  { value: 'NXDOMAIN', label: 'NXDOMAIN (Negative)' },
                ]}
              />

              <Select
                ariaLabel="Sort cached entries"
                value={sortBy}
                onChange={(v) => {
                  setSortBy(v as typeof sortBy)
                  setPage(1)
                }}
                options={[
                  { value: 'hits', label: 'Most Hits' },
                  { value: 'ttl_asc', label: 'Expiring Soon' },
                  { value: 'ttl_desc', label: 'Longest TTL' },
                  { value: 'domain', label: 'Domain (A–Z)' },
                ]}
              />
            </div>
          </div>

          <div className="table-responsive">
            <table className="modern-table fixed-table">
              <thead>
                <tr>
                  <th className="col-fluid">Domain</th>
                  <th className="col-fluid-md">Cached Answers</th>
                  <th className="col-qtype">Type</th>
                  <th className="col-num num">Hits</th>
                  <th className="col-ttl">TTL Remaining</th>
                  {!readOnly && <th className="col-actions-1 text-right">Action</th>}
                </tr>
              </thead>
              <tbody>
                {info.isPending && !info.data ? (
                  <GhostTableRows
                    rows={6}
                    columns={[
                      { width: '74%', className: 'col-fluid' },
                      { width: '64%', className: 'col-fluid-md' },
                      { width: 44, className: 'col-qtype' },
                      { width: 36, align: 'right', className: 'col-num' },
                      { width: 88, className: 'col-ttl' },
                      ...(!readOnly ? [{ width: 26, align: 'right' as const, className: 'col-actions-1' }] : []),
                    ]}
                  />
                ) : rows.length === 0 ? (
                  <tr>
                    <td colSpan={readOnly ? 5 : 6} className="local-dns-empty">
                      {entries === 0
                        ? 'DNS cache is currently empty. Records will populate as devices browse.'
                        : 'No cached records match the current filter.'}
                    </td>
                  </tr>
                ) : (
                  rows.map((row) => {
                    const ttlPct =
                      row.orig_ttl > 0
                        ? Math.max(0, Math.min(100, Math.round((row.ttl_sec / row.orig_ttl) * 100)))
                        : 0
                    const isNX = row.rcode === 'NXDOMAIN'
                    return (
                      <tr key={`${row.domain}|${row.qtype}`}>
                        <td className="domain cell-domain col-fluid" title={row.domain}>
                          <code>{row.domain}</code>
                        </td>
                        <td className="col-fluid-md">
                          {row.answers && row.answers.length > 0 ? (
                            <div className="cache-ans-chips">
                              {row.answers.slice(0, 3).map((a) => (
                                <code
                                  key={a}
                                  className={`cache-ans-chip ${a === 'NXDOMAIN' ? 'is-nx' : ''}`}
                                  title={a}
                                >
                                  {a}
                                </code>
                              ))}
                              {row.answers.length > 3 && (
                                <span className="cache-more-txt">+{row.answers.length - 3}</span>
                              )}
                            </div>
                          ) : isNX ? (
                            <div className="cache-ans-chips">
                              <code className="cache-ans-chip is-nx">NXDOMAIN</code>
                            </div>
                          ) : (
                            <span className="local-dns-muted">NODATA</span>
                          )}
                        </td>
                        <td className="col-qtype">
                          <span className="qtype-badge">{row.qtype}</span>
                        </td>
                        <td className="col-num num">
                          <span className={`cache-hits-pill ${row.hits > 0 ? 'warm' : ''}`}>
                            {row.hits.toLocaleString()}
                          </span>
                        </td>
                        <td className="col-ttl">
                          <div className="cache-ttl-cell">
                            <div className="cache-ttl-top">
                              <span className="cache-ttl-text">{formatTTL(row.ttl_sec)}</span>
                              <span className={`cache-state-pill ${row.state}`}>
                                {row.state}
                              </span>
                            </div>
                            <div className="cache-ttl-bar">
                              <div
                                className={`cache-ttl-fill ${row.state}`}
                                style={{ width: `${ttlPct}%` }}
                              />
                            </div>
                          </div>
                        </td>
                        {!readOnly && (
                          <td className="col-actions-1 text-right">
                            <button
                              type="button"
                              className="qaction-btn purge"
                              title={`Purge ${row.qtype} record for ${row.domain}`}
                              aria-label={`Purge ${row.qtype} cache for ${row.domain}`}
                              disabled={clear.isPending}
                              onClick={() =>
                                clear.mutate({
                                  domain: row.domain,
                                  type: row.qtype,
                                  label: `for ${row.domain} (${row.qtype})`,
                                })
                              }
                            >
                              <RotateCcw size={14} />
                            </button>
                          </td>
                        )}
                      </tr>
                    )
                  })
                )}
              </tbody>
            </table>
          </div>

          <Pagination
            page={page}
            pageSize={pageSize}
            total={total}
            itemCount={rows.length}
            onPageChange={setPage}
            onPageSizeChange={(next) => {
              setPageSize(next)
              setPage(1)
            }}
          />
        </div>

        <Modal
          isOpen={confirmFlush}
          onClose={() => setConfirmFlush(false)}
          title="Flush Entire DNS Cache?"
        >
          <div className="confirm-dialog-content">
            <div className="confirm-dialog-lead">
              <div className="confirm-warning-icon">
                <AlertTriangle size={26} color="var(--block)" />
              </div>
              <p className="modal-description" style={{ margin: 0 }}>
                This will immediately evict all <strong>{entries.toLocaleString()}</strong> cached
                DNS records. Subsequent queries will query upstream resolvers until the cache warms back up.
              </p>
            </div>
            <div className="modal-actions">
              <button
                className="btn btn-secondary"
                onClick={() => setConfirmFlush(false)}
                disabled={flush.isPending}
              >
                Cancel
              </button>
              <button
                className="btn btn-danger"
                onClick={() => flush.mutate()}
                disabled={flush.isPending}
              >
                {flush.isPending ? 'Flushing…' : 'Yes, Flush Cache'}
              </button>
            </div>
          </div>
        </Modal>
      </section>
    </div>
  )
}
