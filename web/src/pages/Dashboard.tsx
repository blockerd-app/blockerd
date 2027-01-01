import { useState, useMemo } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import {
  Area,
  AreaChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { api, ClientStat } from '../api'
import { useToast } from '../components/Toast'
import DeviceIcon from '../components/DeviceIcon'
import { GhostChart, GhostInsightRows, GhostKpiFooter, GhostKpiValue } from '../components/Ghost'
import { copyToClipboard } from '../utils/clipboard'
import {
  Activity,
  ShieldAlert,
  ShieldCheck,
  Zap,
  Layers,
  Check,
  Copy,
  ExternalLink,
  Ban,
  CheckCircle,
  RefreshCw,
  Search,
  Laptop,
  TrendingUp,
  ChevronUp,
} from 'lucide-react'

const OVERVIEW_STORAGE_KEY = 'blockerd.dashboard.overviewOpen'

const RANGES: [string, number][] = [
  ['1h', 1],
  ['6h', 6],
  ['24h', 24],
  ['7d', 168],
  ['30d', 720],
]

const fmt = (n: number) => n.toLocaleString()

interface DashboardProps {
  onNavigate?: (tab: string, filter?: { search?: string; client?: string }) => void
}

export default function Dashboard({ onNavigate }: DashboardProps) {
  const qc = useQueryClient()
  const toast = useToast()
  const [hours, setHours] = useState(24)
  const [domainTab, setDomainTab] = useState<'all' | 'blocked' | 'allowed'>('all')
  const [clientTab, setClientTab] = useState<'total' | 'blocked' | 'allowed'>('total')
  const [domainFilter, setDomainFilter] = useState('')
  const [clientFilter, setClientFilter] = useState('')
  const [chartView, setChartView] = useState<'all' | 'blocked' | 'allowed'>('all')
  const [overviewOpen, setOverviewOpen] = useState<boolean>(() => {
    try {
      const saved = localStorage.getItem(OVERVIEW_STORAGE_KEY)
      return saved === null ? true : saved === '1'
    } catch {
      return true
    }
  })

  const toggleOverview = () => {
    setOverviewOpen((prev) => {
      const next = !prev
      try {
        localStorage.setItem(OVERVIEW_STORAGE_KEY, next ? '1' : '0')
      } catch {
        // ignore storage errors
      }
      return next
    })
  }

  // Queries
  const s = useQuery({
    queryKey: ['summary', hours],
    queryFn: () => api.summary(hours),
    refetchInterval: 10000,
  })
  const tl = useQuery({
    queryKey: ['timeline', hours],
    queryFn: () => api.timeline(hours),
    refetchInterval: 60000,
  })
  const requested = useQuery({
    queryKey: ['top', 'all', hours],
    queryFn: () => api.top('all', hours),
    refetchInterval: 30000,
  })
  const blocked = useQuery({
    queryKey: ['top', 'blocked', hours],
    queryFn: () => api.top('blocked', hours),
    refetchInterval: 30000,
  })
  const allowed = useQuery({
    queryKey: ['top', 'allowed', hours],
    queryFn: () => api.top('allowed', hours),
    refetchInterval: 30000,
  })
  const clients = useQuery({
    queryKey: ['clientStats', hours],
    queryFn: () => api.clientStats(hours),
    refetchInterval: 30000,
  })

  // Quick Rule mutation
  const ruleMutation = useMutation({
    mutationFn: (r: { domain: string; kind: 'allow' | 'deny' }) =>
      api.addRule({ domain: r.domain, kind: r.kind, scope: 'all' }),
    onSuccess: (_, vars) => {
      toast.success(
        vars.kind === 'deny'
          ? `Rule created: Blocked ${vars.domain}`
          : `Rule created: Allowed ${vars.domain}`
      )
      qc.invalidateQueries({ queryKey: ['rules'] })
      qc.invalidateQueries({ queryKey: ['summary'] })
      qc.invalidateQueries({ queryKey: ['top'] })
    },
    onError: (err: Error) => {
      toast.error(err.message || 'Failed to add rule')
    },
  })

  const refreshAll = () => {
    s.refetch()
    tl.refetch()
    requested.refetch()
    blocked.refetch()
    allowed.refetch()
    clients.refetch()
    toast.info('Dashboard refreshed')
  }

  const d = s.data

  // Calculate stats
  const total = d?.total ?? 0
  const blockedCount = d?.blocked ?? 0
  const allowedCount = Math.max(0, total - blockedCount)
  const cachedCount = d?.cached ?? 0
  const blockPercent = d?.percent_blocked ?? 0
  const cacheHitRate = total > 0 ? (cachedCount / total) * 100 : 0
  const blocklistSize = d?.blocklist_size ?? 0
  const uniqueDomains = d?.unique_domains ?? 0

  // Format chart time ticks
  const formatTimeTick = (t: number) => {
    const date = new Date(t)
    if (hours <= 24) {
      return date.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
    } else if (hours <= 168) {
      return `${date.toLocaleDateString([], { weekday: 'short' })} ${date.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}`
    }
    return date.toLocaleDateString([], { month: 'short', day: 'numeric' })
  }

  // Active top domain list
  const activeDomainList = useMemo(() => {
    let list =
      domainTab === 'all'
        ? requested.data ?? []
        : domainTab === 'blocked'
          ? blocked.data ?? []
          : allowed.data ?? []
    if (domainFilter.trim()) {
      const q = domainFilter.toLowerCase().trim()
      list = list.filter((item) => item.domain.toLowerCase().includes(q))
    }
    return list
  }, [domainTab, requested.data, blocked.data, allowed.data, domainFilter])

  const maxDomainCount = activeDomainList[0]?.count ?? 1

  // Client stats sorting & filtering
  const activeClientList = useMemo(() => {
    let list = [...(clients.data ?? [])]
    if (clientTab === 'total') {
      list = list.filter((c) => c.total > 0).sort((a, b) => b.total - a.total)
    } else if (clientTab === 'blocked') {
      list = list.filter((c) => c.blocked > 0).sort((a, b) => b.blocked - a.blocked)
    } else {
      list = list.filter((c) => c.allowed > 0).sort((a, b) => b.allowed - a.allowed)
    }
    if (clientFilter.trim()) {
      const q = clientFilter.toLowerCase().trim()
      list = list.filter(
        (c) =>
          c.name.toLowerCase().includes(q) ||
          (c.vendor ?? '').toLowerCase().includes(q) ||
          (c.hostname ?? '').toLowerCase().includes(q) ||
          (c.mac ?? '').toLowerCase().includes(q),
      )
    }
    return list.slice(0, 10)
  }, [clients.data, clientTab, clientFilter])

  const maxClientVal =
    activeClientList[0]
      ? clientTab === 'total'
        ? activeClientList[0].total
        : clientTab === 'blocked'
          ? activeClientList[0].blocked
          : activeClientList[0].allowed
      : 1

  // Copy domain helper
  const [copiedDomain, setCopiedDomain] = useState<string | null>(null)
  const copyDomain = async (domain: string) => {
    const ok = await copyToClipboard(domain)
    if (ok) {
      setCopiedDomain(domain)
      setTimeout(() => setCopiedDomain((cur) => (cur === domain ? null : cur)), 1600)
      toast.success(`Copied ${domain} to clipboard`)
    } else {
      toast.error(`Could not copy ${domain}`)
    }
  }

  // Timeline peak
  const timelineMax = useMemo(() => {
    if (!tl.data || tl.data.length === 0) return 0
    return Math.max(...tl.data.map((b) => b.total))
  }, [tl.data])

  const rangeLabel =
    hours === 1
      ? 'Last 1h'
      : hours === 6
        ? 'Last 6h'
        : hours === 24
          ? 'Last 24h'
          : hours === 168
            ? 'Last 7d'
            : 'Last 30d'

  // Dynamic Y-axis width scaled generously so rem-sized labels (0-99, 100-999, 1.25k+) never clip on HiDPI/Comfortable density
  const yAxisWidth = timelineMax >= 1_000 ? 54 : timelineMax >= 100 ? 38 : 28

  return (
    <div className="dashboard-container">
      {/* Unified Traffic Overview + KPI Panel */}
      <section className={`panel overview-panel ${overviewOpen ? '' : 'collapsed'}`}>
        <div className="qlog-insights-header">
          <div className="qlog-insights-title-wrap">
            <div className="qlog-insights-icon">
              <Activity size={15} />
            </div>
            <h3>Traffic Overview</h3>
            <span className="qlog-insights-meta">
              {d
                ? `${fmt(total)} queries · ${blockPercent.toFixed(1)}% blocked · ${rangeLabel}`
                : rangeLabel}
            </span>
            <span className="live-indicator overview-live-pill">
              <span className="live-dot" />
              <span>Live Sync</span>
            </span>
          </div>

          <div className="qlog-insights-controls">
            <div className="segmented-control qlog-range-seg" role="group" aria-label="Select time range">
              {RANGES.map(([name, h]) => (
                <button
                  key={h}
                  type="button"
                  className={`segment-btn ${hours === h ? 'active' : ''}`}
                  onClick={() => setHours(h)}
                >
                  {name}
                </button>
              ))}
            </div>

            <button
              type="button"
              className="btn btn-ghost btn-sm qlog-insights-toggle"
              onClick={refreshAll}
              title="Refresh dashboard metrics"
              aria-label="Refresh metrics"
            >
              <RefreshCw size={13} className={s.isFetching ? 'spin' : ''} />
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

        {/* Collapsible KPI Stat Cards */}
        <div
          className={`panel-collapse-body ${overviewOpen ? '' : 'is-collapsed'}`}
          aria-hidden={!overviewOpen}
        >
          <div className="panel-collapse-inner">
            <div className="kpi-grid">
        {/* Total Queries */}
        <div className="kpi-card">
          <div className="kpi-header">
            <span className="kpi-title">Total Queries</span>
            <div className="kpi-icon kpi-icon-neutral">
              <Activity size={18} />
            </div>
          </div>
          {!d && s.isPending ? (
            <>
              <GhostKpiValue width={92} />
              <GhostKpiFooter width={124} />
            </>
          ) : (
            <>
              <div className="kpi-value">{d ? fmt(total) : '–'}</div>
              <div className="kpi-footer">
                <span className="kpi-subtext">
                  {d ? `${fmt(uniqueDomains)} unique domains` : 'No queries yet'}
                </span>
              </div>
            </>
          )}
        </div>

        {/* Queries Blocked */}
        <div className="kpi-card kpi-card-block">
          <div className="kpi-header">
            <span className="kpi-title">Queries Blocked</span>
            <div className="kpi-icon kpi-icon-block">
              <ShieldAlert size={18} />
            </div>
          </div>
          {!d && s.isPending ? (
            <>
              <GhostKpiValue width={84} />
              <GhostKpiFooter width={132} />
            </>
          ) : (
            <>
              <div className="kpi-value text-block">{d ? fmt(blockedCount) : '–'}</div>
              <div className="kpi-footer">
                <span className="badge badge-block">
                  {d ? `${blockPercent.toFixed(1)}% blocked` : '–'}
                </span>
                <div className="mini-progress-bar">
                  <div
                    className="mini-progress-fill fill-block"
                    style={{ width: `${Math.min(100, blockPercent)}%` }}
                  />
                </div>
              </div>
            </>
          )}
        </div>

        {/* Queries Allowed */}
        <div className="kpi-card kpi-card-allow">
          <div className="kpi-header">
            <span className="kpi-title">Queries Allowed</span>
            <div className="kpi-icon kpi-icon-allow">
              <ShieldCheck size={18} />
            </div>
          </div>
          {!d && s.isPending ? (
            <>
              <GhostKpiValue width={88} />
              <GhostKpiFooter width={132} />
            </>
          ) : (
            <>
              <div className="kpi-value text-allow">{d ? fmt(allowedCount) : '–'}</div>
              <div className="kpi-footer">
                <span className="badge badge-allow">
                  {d && total > 0 ? `${(100 - blockPercent).toFixed(1)}% allowed` : '–'}
                </span>
                <div className="mini-progress-bar">
                  <div
                    className="mini-progress-fill fill-allow"
                    style={{ width: `${Math.min(100, 100 - blockPercent)}%` }}
                  />
                </div>
              </div>
            </>
          )}
        </div>

        {/* Cache Hit Rate */}
        <div className="kpi-card">
          <div className="kpi-header">
            <span className="kpi-title">Cache Hits</span>
            <div className="kpi-icon kpi-icon-cache">
              <Zap size={18} />
            </div>
          </div>
          {!d && s.isPending ? (
            <>
              <GhostKpiValue width={80} />
              <GhostKpiFooter width={104} />
            </>
          ) : (
            <>
              <div className="kpi-value">{d ? fmt(cachedCount) : '–'}</div>
              <div className="kpi-footer">
                <span className="badge badge-neutral">
                  {d ? `${cacheHitRate.toFixed(1)}% hit rate` : '–'}
                </span>
              </div>
            </>
          )}
        </div>

            {/* Active Blocklist Rules */}
            <div className="kpi-card">
              <div className="kpi-header">
                <span className="kpi-title">Blocklist Rules</span>
                <div className="kpi-icon kpi-icon-rules">
                  <Layers size={18} />
                </div>
              </div>
              {!d && s.isPending ? (
                <>
                  <GhostKpiValue width={96} />
                  <GhostKpiFooter width={118} />
                </>
              ) : (
                <>
                  <div className="kpi-value">{d ? fmt(blocklistSize) : '–'}</div>
                  <div className="kpi-footer">
                    <span className="kpi-subtext">Active domain definitions</span>
                  </div>
                </>
              )}
            </div>
            </div>
          </div>
        </div>
      </section>

      {/* Queries Over Time Chart Panel */}
      <section className="panel chart-panel">
        <div className="panel-header">
          <div className="panel-title-group">
            <div className="panel-icon-badge">
              <TrendingUp size={18} />
            </div>
            <div>
              <h2>Query Traffic Over Time</h2>
              <p className="panel-subtitle">
                DNS query distribution across allowed and blocked requests
              </p>
            </div>
          </div>

          <div className="chart-header-actions">
            {timelineMax > 0 && (
              <span className="chart-peak-chip">
                Peak: <strong>{fmt(timelineMax)}</strong> / bucket
              </span>
            )}
            <div className="segmented-control">
              <button
                className={`segment-btn ${chartView === 'all' ? 'active' : ''}`}
                onClick={() => setChartView('all')}
              >
                All
              </button>
              <button
                className={`segment-btn ${chartView === 'blocked' ? 'active' : ''}`}
                onClick={() => setChartView('blocked')}
              >
                Blocked
              </button>
              <button
                className={`segment-btn ${chartView === 'allowed' ? 'active' : ''}`}
                onClick={() => setChartView('allowed')}
              >
                Allowed
              </button>
            </div>
          </div>
        </div>

        <div className="chart-wrapper">
          {tl.isPending && !tl.data ? (
            <GhostChart height={260} />
          ) : (
          <ResponsiveContainer width="100%" height={260}>
            <AreaChart data={tl.data ?? []} margin={{ top: 10, right: 6, left: 0, bottom: 4 }}>
              <defs>
                <linearGradient id="gradientAllow" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="5%" stopColor="var(--allow)" stopOpacity={0.4} />
                  <stop offset="95%" stopColor="var(--allow)" stopOpacity={0.0} />
                </linearGradient>
                <linearGradient id="gradientBlock" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="5%" stopColor="var(--block)" stopOpacity={0.5} />
                  <stop offset="95%" stopColor="var(--block)" stopOpacity={0.0} />
                </linearGradient>
              </defs>
              <CartesianGrid stroke="var(--line)" strokeDasharray="3 3" vertical={false} />
              <XAxis
                dataKey="t"
                tickFormatter={formatTimeTick}
                stroke="var(--muted)"
                tick={{ fontSize: '0.8125rem', fill: 'var(--muted)' }}
                tickLine={false}
                axisLine={{ stroke: 'var(--line)' }}
                minTickGap={34}
                tickMargin={6}
                padding={{ left: 0, right: 0 }}
              />
              <YAxis
                stroke="var(--muted)"
                tick={{ fontSize: '0.8125rem', fill: 'var(--muted)' }}
                tickLine={false}
                axisLine={false}
                allowDecimals={false}
                width={yAxisWidth}
                tickMargin={8}
                tickFormatter={(v: number) => {
                  if (v >= 1_000_000) return `${Number((v / 1_000_000).toFixed(2))}M`
                  if (v >= 1_000) return `${Number((v / 1_000).toFixed(2))}k`
                  return String(Math.round(v))
                }}
              />
              <Tooltip content={<CustomTooltip />} />
              {(chartView === 'all' || chartView === 'allowed') && (
                <Area
                  type="monotone"
                  dataKey="total"
                  name="Allowed & Total"
                  stroke="var(--allow)"
                  strokeWidth={2}
                  fill="url(#gradientAllow)"
                />
              )}
              {(chartView === 'all' || chartView === 'blocked') && (
                <Area
                  type="monotone"
                  dataKey="blocked"
                  name="Blocked"
                  stroke="var(--block)"
                  strokeWidth={2}
                  fill="url(#gradientBlock)"
                />
              )}
            </AreaChart>
          </ResponsiveContainer>
          )}
        </div>
      </section>

      {/* Two Column Section: Top Domains & Top Clients */}
      <div className="two-col-grid">
        {/* Top Domains Card */}
        <section className="panel insight-card">
          <div className="panel-header">
            <div className="panel-title-group">
              <div className="panel-icon-badge">
                <Activity size={18} />
              </div>
              <div>
                <h2>Top Domains</h2>
                <p className="panel-subtitle">Most active hostnames queried across the network</p>
              </div>
            </div>
          </div>

          <div className="panel-filter-row">
            <div className="panel-search-bar">
              <Search size={14} className="search-icon" />
              <input
                type="text"
                placeholder="Filter top domains…"
                value={domainFilter}
                onChange={(e) => setDomainFilter(e.target.value)}
                className="search-input"
              />
              {domainFilter && (
                <button
                  type="button"
                  className="clear-search-btn"
                  aria-label="Clear filter"
                  onClick={() => setDomainFilter('')}
                >
                  ×
                </button>
              )}
            </div>

            <div className="segmented-control">
              <button
                className={`segment-btn ${domainTab === 'all' ? 'active' : ''}`}
                onClick={() => setDomainTab('all')}
              >
                All
              </button>
              <button
                className={`segment-btn ${domainTab === 'blocked' ? 'active' : ''}`}
                onClick={() => setDomainTab('blocked')}
              >
                Blocked
              </button>
              <button
                className={`segment-btn ${domainTab === 'allowed' ? 'active' : ''}`}
                onClick={() => setDomainTab('allowed')}
              >
                Allowed
              </button>
            </div>
          </div>

          <div className="insight-list">
            {(domainTab === 'blocked'
              ? blocked.isPending && !blocked.data
              : domainTab === 'allowed'
                ? allowed.isPending && !allowed.data
                : requested.isPending && !requested.data) ? (
              <GhostInsightRows count={6} />
            ) : activeDomainList.length === 0 ? (
              <p className="empty">No domains found in this period.</p>
            ) : (
              activeDomainList.map((item, idx) => {
                const pct = Math.max(4, Math.round((item.count / maxDomainCount) * 100))
                const isBlockedTab = domainTab === 'blocked'
                return (
                  <div key={item.domain} className="insight-row">
                    <span className="rank-badge">{idx + 1}</span>

                    <div className="insight-info">
                      <div className="insight-domain-line">
                        <span className="insight-name" title={item.domain}>
                          {item.domain}
                        </span>
                        <button
                          className={`icon-action-btn copy-btn-anim ${copiedDomain === item.domain ? 'copied' : ''}`}
                          title={copiedDomain === item.domain ? 'Copied!' : 'Copy domain'}
                          onClick={() => copyDomain(item.domain)}
                        >
                          {copiedDomain === item.domain ? <Check size={12} /> : <Copy size={12} />}
                        </button>
                        {onNavigate && (
                          <button
                            className="icon-action-btn"
                            title="Inspect in Query Log"
                            onClick={() => onNavigate('Query log', { search: item.domain })}
                          >
                            <ExternalLink size={12} />
                          </button>
                        )}
                      </div>

                      {/* Visual Volume Bar */}
                      <div className="insight-bar-bg">
                        <div
                          className={`insight-bar-fill ${isBlockedTab ? 'fill-block' : 'fill-allow'}`}
                          style={{ width: `${pct}%` }}
                        />
                      </div>
                    </div>

                    <div className="insight-actions">
                      <span className="count-badge">{fmt(item.count)}</span>

                      {/* Quick Block / Quick Allow Action */}
                      {isBlockedTab ? (
                        <button
                          className="btn-quick-action allow"
                          title="Whitelist domain"
                          disabled={ruleMutation.isPending}
                          onClick={() =>
                            ruleMutation.mutate({ domain: item.domain, kind: 'allow' })
                          }
                        >
                          <CheckCircle size={13} />
                          <span>Allow</span>
                        </button>
                      ) : (
                        <button
                          className="btn-quick-action block"
                          title="Block domain"
                          disabled={ruleMutation.isPending}
                          onClick={() =>
                            ruleMutation.mutate({ domain: item.domain, kind: 'deny' })
                          }
                        >
                          <Ban size={13} />
                          <span>Block</span>
                        </button>
                      )}
                    </div>
                  </div>
                )
              })
            )}
          </div>
        </section>

        {/* Top Clients Card */}
        <section className="panel insight-card">
          <div className="panel-header">
            <div className="panel-title-group">
              <div className="panel-icon-badge">
                <Laptop size={18} />
              </div>
              <div>
                <h2>Client Devices</h2>
                <p className="panel-subtitle">Query distribution per configured or detected client</p>
              </div>
            </div>
          </div>

          <div className="panel-filter-row">
            <div className="panel-search-bar">
              <Search size={14} className="search-icon" />
              <input
                type="text"
                placeholder="Filter client devices…"
                value={clientFilter}
                onChange={(e) => setClientFilter(e.target.value)}
                className="search-input"
              />
              {clientFilter && (
                <button
                  type="button"
                  className="clear-search-btn"
                  aria-label="Clear client filter"
                  onClick={() => setClientFilter('')}
                >
                  ×
                </button>
              )}
            </div>

            <div className="segmented-control">
              <button
                className={`segment-btn ${clientTab === 'total' ? 'active' : ''}`}
                onClick={() => setClientTab('total')}
              >
                Volume
              </button>
              <button
                className={`segment-btn ${clientTab === 'blocked' ? 'active' : ''}`}
                onClick={() => setClientTab('blocked')}
              >
                Blocked
              </button>
              <button
                className={`segment-btn ${clientTab === 'allowed' ? 'active' : ''}`}
                onClick={() => setClientTab('allowed')}
              >
                Allowed
              </button>
            </div>
          </div>

          <div className="insight-list">
            {clients.isPending && !clients.data ? (
              <GhostInsightRows count={6} />
            ) : activeClientList.length === 0 ? (
              <p className="empty">
                {clientFilter.trim()
                  ? 'No matching clients found.'
                  : 'No client activity recorded yet.'}
              </p>
            ) : (
              activeClientList.map((c, idx) => {
                const val =
                  clientTab === 'total' ? c.total : clientTab === 'blocked' ? c.blocked : c.allowed
                const pct = Math.max(4, Math.round((val / maxClientVal) * 100))
                const clientBlockRate = c.total > 0 ? (c.blocked / c.total) * 100 : 0
                return (
                  <div key={c.name} className="insight-row">
                    <span className="rank-badge">{idx + 1}</span>

                    <div className="insight-info">
                      <div className="insight-domain-line">
                        <DeviceIcon type={c.device_type} size={13} className="insight-device-icon" />
                        <span
                          className="insight-name"
                          title={[c.name, c.vendor, c.mac].filter(Boolean).join(' · ')}
                        >
                          {c.name}
                        </span>
                        {c.vendor && (
                          <span
                            className={`vendor-pill ${c.vendor === 'Private MAC' ? 'private' : ''}`}
                          >
                            {c.vendor}
                          </span>
                        )}
                        {onNavigate && (
                          <button
                            className="icon-action-btn"
                            title="Inspect client queries"
                            onClick={() => onNavigate('Query log', { client: c.name })}
                          >
                            <ExternalLink size={12} />
                          </button>
                        )}
                        <span className="client-rate-pill">
                          {clientBlockRate.toFixed(0)}% blocked
                        </span>
                      </div>

                      <div className="insight-bar-bg">
                        <div
                          className={`insight-bar-fill ${clientTab === 'blocked' ? 'fill-block' : 'fill-allow'}`}
                          style={{ width: `${pct}%` }}
                        />
                      </div>
                    </div>

                    <div className="insight-actions">
                      <span className="count-badge">{fmt(val)}</span>
                    </div>
                  </div>
                )
              })
            )}
          </div>
        </section>
      </div>
    </div>
  )
}

// Custom Recharts Tooltip
function CustomTooltip({ active, payload, label }: any) {
  if (!active || !payload || !payload.length) return null
  const data = payload[0]?.payload
  if (!data) return null

  const timeStr = new Date(Number(label)).toLocaleString()
  const total = data.total ?? 0
  const blocked = data.blocked ?? 0
  const allowed = Math.max(0, total - blocked)
  const blockPercent = total > 0 ? ((blocked / total) * 100).toFixed(1) : '0.0'

  return (
    <div className="chart-tooltip">
      <div className="tooltip-time">{timeStr}</div>
      <div className="tooltip-row">
        <span className="tooltip-dot dot-allow" />
        <span className="tooltip-label">Allowed Queries:</span>
        <span className="tooltip-value">{fmt(allowed)}</span>
      </div>
      <div className="tooltip-row">
        <span className="tooltip-dot dot-block" />
        <span className="tooltip-label">Blocked Queries:</span>
        <span className="tooltip-value">{fmt(blocked)}</span>
      </div>
      <div className="tooltip-divider" />
      <div className="tooltip-row tooltip-total">
        <span className="tooltip-label">Total in interval:</span>
        <span className="tooltip-value">{fmt(total)}</span>
      </div>
      <div className="tooltip-block-rate">
        <span>Block Ratio:</span>
        <span className="badge badge-block">{blockPercent}%</span>
      </div>
    </div>
  )
}
