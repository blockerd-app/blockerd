import { useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Cell, Pie, PieChart, ResponsiveContainer, Tooltip } from 'recharts'
import { ChevronUp, PieChart as PieChartIcon } from 'lucide-react'
import { api, BreakdownSlice } from '../api'

const STORAGE_KEY = 'blockerd.qlog.chartsOpen'

const RANGES: [string, number][] = [
  ['1h', 1],
  ['24h', 24],
  ['7d', 168],
  ['All', 0],
]

const OUTCOME_COLORS: Record<string, string> = {
  Cached: 'var(--accent)',
  Forwarded: 'var(--allow)',
  Blocked: 'var(--block)',
  'Local DNS': 'var(--warning)',
}

const PALETTE = [
  'var(--accent)',
  'var(--allow)',
  '#b49ac9',
  'var(--warning)',
  '#7fb5b0',
  'var(--muted)',
]

function fmtCompact(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`
  if (n >= 10_000) return `${(n / 1_000).toFixed(0)}k`
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}k`
  return n.toLocaleString()
}

function formatUpstreamLabel(raw: string): string {
  const s = raw.trim()
  switch (s) {
    case 'local-record':
      return 'Local Record'
    case 'mdns':
      return 'mDNS (.local)'
    case 'local-forward':
      return 'LAN Forward'
    case 'builtin':
      return 'Built-in'
    case 'local-nxdomain':
      return 'Local NXDOMAIN'
    default:
      break
  }
  if (s.startsWith('https://') || s.startsWith('http://')) {
    try {
      const u = new URL(s)
      return `${u.host} (DoH)`
    } catch {
      return s
    }
  }
  return s.replace(/:53$/, '')
}

interface DonutDatum {
  name: string
  rawName: string
  value: number
  color: string
  pct: number
}

function DonutTooltip({
  active,
  payload,
}: {
  active?: boolean
  payload?: Array<{ payload: DonutDatum }>
}) {
  if (!active || !payload?.length) return null
  const d = payload[0].payload
  return (
    <div className="qlog-donut-tooltip">
      <div className="qlog-donut-tip-head">
        <span className="qlog-legend-dot" style={{ backgroundColor: d.color }} />
        <span className="qlog-donut-tip-name">{d.name}</span>
      </div>
      <div className="qlog-donut-tip-val">
        <strong>{d.value.toLocaleString()}</strong>
        <span>({d.pct.toFixed(1)}%)</span>
      </div>
    </div>
  )
}

const GHOST_LEGEND_WIDTHS = ['72%', '56%', '64%', '46%']

function DonutCard({
  title,
  data,
  centerValue,
  centerLabel,
  emptyText,
  loading,
  onSelect,
  activeRawName,
}: {
  title: string
  data: DonutDatum[]
  centerValue: string
  centerLabel: string
  emptyText: string
  loading?: boolean
  onSelect?: (item: DonutDatum) => void
  activeRawName?: string
}) {
  const hasData = data.length > 0

  return (
    <div className={`qlog-donut-card ${loading ? 'is-loading' : ''}`} aria-busy={loading || undefined}>
      <div className="qlog-donut-title">{title}</div>
      {loading ? (
        <div className="qlog-donut-body qlog-donut-skeleton" aria-hidden="true">
          <div className="qlog-donut-ring qlog-skeleton-ring-wrap">
            <div className="qlog-skeleton-ring" />
            <div className="qlog-donut-center">
              <span className="qlog-skeleton-bar qlog-skeleton-val" />
              <span className="qlog-skeleton-bar qlog-skeleton-lbl" />
            </div>
          </div>
          <ul className="qlog-donut-legend">
            {GHOST_LEGEND_WIDTHS.map((w, i) => (
              <li key={i} className="qlog-legend-row">
                <span className="qlog-legend-dot qlog-skeleton-dot" />
                <span className="qlog-skeleton-bar qlog-skeleton-name" style={{ width: w }} />
                <span className="qlog-skeleton-bar qlog-skeleton-pct" />
              </li>
            ))}
          </ul>
        </div>
      ) : !hasData ? (
        <div className="qlog-donut-empty">{emptyText}</div>
      ) : (
        <div className="qlog-donut-body">
          <div className="qlog-donut-ring">
            <ResponsiveContainer width="100%" height={124}>
              <PieChart>
                <Pie
                  data={data}
                  dataKey="value"
                  nameKey="name"
                  cx="50%"
                  cy="50%"
                  innerRadius={37}
                  outerRadius={54}
                  paddingAngle={data.length > 1 ? 2 : 0}
                  cornerRadius={3}
                  stroke="none"
                  isAnimationActive={false}
                  onClick={onSelect ? (_, idx) => data[idx] && onSelect(data[idx]) : undefined}
                  style={onSelect ? { cursor: 'pointer' } : undefined}
                >
                  {data.map((entry) => (
                    <Cell
                      key={entry.rawName}
                      fill={entry.color}
                      opacity={activeRawName && activeRawName !== entry.rawName ? 0.35 : 1}
                    />
                  ))}
                </Pie>
                <Tooltip content={<DonutTooltip />} />
              </PieChart>
            </ResponsiveContainer>
            <div className="qlog-donut-center" aria-hidden="true">
              <span className="qlog-donut-center-val">{centerValue}</span>
              <span className="qlog-donut-center-lbl">{centerLabel}</span>
            </div>
          </div>

          <ul className="qlog-donut-legend">
            {data.map((item) => {
              const interactive = Boolean(onSelect)
              const isActive = activeRawName === item.rawName
              const content = (
                <>
                  <span className="qlog-legend-dot" style={{ backgroundColor: item.color }} />
                  <span className="qlog-legend-name" title={item.rawName}>
                    {item.name}
                  </span>
                  <span className="qlog-legend-pct">{item.pct >= 1 || item.pct === 0 ? `${Math.round(item.pct)}%` : '<1%'}</span>
                </>
              )
              return (
                <li key={item.rawName}>
                  {interactive ? (
                    <button
                      type="button"
                      className={`qlog-legend-row clickable ${isActive ? 'active' : ''}`}
                      onClick={() => onSelect?.(item)}
                      title={`Filter log by ${item.name}`}
                    >
                      {content}
                    </button>
                  ) : (
                    <div className="qlog-legend-row">{content}</div>
                  )}
                </li>
              )
            })}
          </ul>
        </div>
      )}
    </div>
  )
}

function toDonutData(
  slices: BreakdownSlice[],
  opts?: {
    colorMap?: Record<string, string>
    formatName?: (s: string) => string
  },
): DonutDatum[] {
  const sum = slices.reduce((acc, s) => acc + s.count, 0)
  if (sum <= 0) return []
  return slices.map((s, i) => ({
    name: opts?.formatName ? opts.formatName(s.name) : s.name,
    rawName: s.name,
    value: s.count,
    color: opts?.colorMap?.[s.name] ?? PALETTE[i % PALETTE.length],
    pct: (s.count / sum) * 100,
  }))
}

interface QueryLogInsightsProps {
  search: string
  status: '' | '1' | '0'
  clientFilter: string
  clientLabel?: string
  onToggleStatus: (next: '' | '1' | '0') => void
}

export default function QueryLogInsights({
  search,
  status,
  clientFilter,
  clientLabel,
  onToggleStatus,
}: QueryLogInsightsProps) {
  const [open, setOpen] = useState<boolean>(() => {
    try {
      const saved = localStorage.getItem(STORAGE_KEY)
      return saved === null ? true : saved === '1'
    } catch {
      return true
    }
  })
  const [hours, setHours] = useState<number>(24)

  const toggleOpen = () => {
    setOpen((prev) => {
      const next = !prev
      try {
        localStorage.setItem(STORAGE_KEY, next ? '1' : '0')
      } catch {
        // ignore storage errors
      }
      return next
    })
  }

  const q = useQuery({
    queryKey: ['query-breakdown', hours, search, status, clientFilter],
    queryFn: () =>
      api.queryBreakdown({
        hours,
        search,
        blocked: status,
        client: clientFilter || undefined,
      }),
    enabled: open,
    placeholderData: keepPreviousData,
    refetchInterval: open ? 15000 : false,
  })

  const bd = q.data
  const isInitialLoading = q.isPending && !bd
  const total = bd?.total ?? 0
  const outcomes = toDonutData(bd?.outcomes ?? [], { colorMap: OUTCOME_COLORS })
  const qtypes = toDonutData(bd?.qtypes ?? [])
  const upstreams = toDonutData(bd?.upstreams ?? [], { formatName: formatUpstreamLabel })

  const blockedSlice = outcomes.find((o) => o.rawName === 'Blocked')
  const outcomeCenterVal = blockedSlice ? `${blockedSlice.pct.toFixed(1)}%` : fmtCompact(total)
  const outcomeCenterLbl = blockedSlice ? 'blocked' : 'queries'

  const topQType = qtypes[0]
  const qtypeCenterVal = topQType ? `${Math.round(topQType.pct)}%` : '–'
  const qtypeCenterLbl = topQType ? topQType.name : 'types'

  const upstreamSum = upstreams.reduce((acc, u) => acc + u.value, 0)
  const upstreamCenterVal = fmtCompact(upstreamSum)
  const upstreamCenterLbl = 'resolved'

  const rangeLabel = hours === 0 ? 'All history' : hours === 1 ? 'Last 1h' : hours === 24 ? 'Last 24h' : 'Last 7d'
  const filterTags = [
    clientLabel ? `Client: ${clientLabel}` : null,
    search ? `Search: "${search}"` : null,
    status === '1' ? 'Blocked only' : status === '0' ? 'Allowed only' : null,
  ].filter(Boolean) as string[]

  const handleOutcomeSelect = (item: DonutDatum) => {
    if (item.rawName === 'Blocked') {
      onToggleStatus(status === '1' ? '' : '1')
    } else {
      onToggleStatus(status === '0' ? '' : '0')
    }
  }

  return (
    <section className={`panel qlog-insights-panel ${open ? '' : 'collapsed'}`}>
      <div className="qlog-insights-header">
        <div className="qlog-insights-title-wrap">
          <div className="qlog-insights-icon">
            <PieChartIcon size={15} />
          </div>
          <h3>Query Breakdown</h3>
          {(open || q.data) && (
            <span className="qlog-insights-meta">
              {q.isLoading ? 'Loading…' : `${total.toLocaleString()} queries · ${rangeLabel}`}
            </span>
          )}
          {filterTags.map((tag) => (
            <span key={tag} className="qlog-insights-chip">
              {tag}
            </span>
          ))}
        </div>

        <div className="qlog-insights-controls">
          <div
            className={`segmented-control qlog-range-seg qlog-range-fade ${open ? '' : 'is-hidden'}`}
            role="group"
            aria-label="Breakdown time range"
          >
            {RANGES.map(([label, h]) => (
              <button
                key={h}
                type="button"
                className={`segment-btn ${hours === h ? 'active' : ''}`}
                onClick={() => setHours(h)}
                tabIndex={open ? 0 : -1}
              >
                {label}
              </button>
            ))}
          </div>
          <button
            type="button"
            className="btn btn-ghost btn-sm qlog-insights-toggle"
            onClick={toggleOpen}
            aria-expanded={open}
          >
            <ChevronUp size={14} className={`collapse-chevron ${open ? '' : 'rotated'}`} />
            <span>{open ? 'Hide' : 'Show Charts'}</span>
          </button>
        </div>
      </div>

      <div className={`panel-collapse-body ${open ? '' : 'is-collapsed'}`} aria-hidden={!open}>
        <div className="panel-collapse-inner">
          <div className="qlog-insights-grid">
            <DonutCard
              title="Resolution Mix"
              data={outcomes}
              centerValue={outcomeCenterVal}
              centerLabel={outcomeCenterLbl}
              emptyText="No queries in this window"
              loading={isInitialLoading}
              onSelect={handleOutcomeSelect}
              activeRawName={status === '1' ? 'Blocked' : undefined}
            />
            <DonutCard
              title="Query Types"
              data={qtypes}
              centerValue={qtypeCenterVal}
              centerLabel={qtypeCenterLbl}
              emptyText="No record types logged"
              loading={isInitialLoading}
            />
            <DonutCard
              title="Upstreams & Local"
              data={upstreams}
              centerValue={upstreamCenterVal}
              centerLabel={upstreamCenterLbl}
              emptyText={status === '1' ? 'Blocked queries use no upstream' : 'All traffic served from cache'}
              loading={isInitialLoading}
            />
          </div>
        </div>
      </div>
    </section>
  )
}
