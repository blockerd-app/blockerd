import type { CSSProperties } from 'react'

export function GhostBar({
  width = '100%',
  height = 12,
  radius = 999,
  className = '',
  style,
}: {
  width?: number | string
  height?: number | string
  radius?: number | string
  className?: string
  style?: CSSProperties
}) {
  return (
    <span
      className={`ghost-bar ${className}`.trim()}
      aria-hidden="true"
      style={{
        width,
        height,
        borderRadius: radius,
        ...style,
      }}
    />
  )
}

export function GhostKpiValue({ width = 88 }: { width?: number | string }) {
  return (
    <div className="kpi-value ghost-kpi-value" aria-hidden="true">
      <GhostBar width={width} height={26} radius={8} />
    </div>
  )
}

export function GhostKpiFooter({ width = 112 }: { width?: number | string }) {
  return (
    <div className="kpi-footer" aria-hidden="true">
      <GhostBar width={width} height={14} radius={999} />
    </div>
  )
}

const CHART_BAR_HEIGHTS = [28, 44, 38, 62, 54, 78, 66, 84, 58, 72, 48, 64, 76, 52, 68, 42]

export function GhostChart({ height = 260 }: { height?: number }) {
  return (
    <div className="ghost-chart" style={{ height }} aria-busy="true" aria-label="Loading chart">
      <div className="ghost-chart-grid" aria-hidden="true">
        <span />
        <span />
        <span />
        <span />
      </div>
      <div className="ghost-chart-bars" aria-hidden="true">
        {CHART_BAR_HEIGHTS.map((pct, i) => (
          <div key={i} className="ghost-chart-col">
            <span className="ghost-bar ghost-chart-bar" style={{ height: `${pct}%` }} />
          </div>
        ))}
      </div>
    </div>
  )
}

const INSIGHT_NAME_WIDTHS = ['68%', '54%', '76%', '60%', '48%', '70%']
const INSIGHT_BAR_WIDTHS = ['88%', '72%', '60%', '48%', '36%', '26%']

export function GhostInsightRows({ count = 6 }: { count?: number }) {
  return (
    <div className="ghost-insight-list" aria-busy="true" aria-label="Loading items">
      {Array.from({ length: count }).map((_, i) => (
        <div key={i} className="insight-row ghost-insight-row" aria-hidden="true">
          <GhostBar width={22} height={22} radius={6} />
          <div className="insight-info">
            <div className="insight-domain-line">
              <GhostBar width={INSIGHT_NAME_WIDTHS[i % INSIGHT_NAME_WIDTHS.length]} height={12} />
            </div>
            <div className="insight-bar-bg">
              <GhostBar width={INSIGHT_BAR_WIDTHS[i % INSIGHT_BAR_WIDTHS.length]} height={6} />
            </div>
          </div>
          <div className="insight-actions">
            <GhostBar width={42} height={20} radius={999} />
            <GhostBar width={54} height={24} radius={8} />
          </div>
        </div>
      ))}
    </div>
  )
}

export interface GhostColumn {
  width: string | number
  height?: number
  align?: 'left' | 'right'
  className?: string
}

const ROW_SCALE = [1, 0.82, 0.92, 0.74, 0.88, 0.78]

export function GhostTableRows({
  rows = 6,
  columns,
}: {
  rows?: number
  columns: GhostColumn[]
}) {
  return (
    <>
      {Array.from({ length: rows }).map((_, rIdx) => {
        const scale = ROW_SCALE[rIdx % ROW_SCALE.length]
        return (
          <tr key={`ghost-${rIdx}`} className="ghost-table-row" aria-hidden="true">
            {columns.map((col, cIdx) => {
              let w = col.width
              if (cIdx === 0 && typeof w === 'string' && w.endsWith('%')) {
                const n = parseFloat(w)
                if (!Number.isNaN(n)) w = `${Math.round(n * scale)}%`
              }
              return (
                <td
                  key={cIdx}
                  className={`${col.className ?? ''} ${col.align === 'right' ? 'text-right' : ''}`.trim()}
                >
                  <GhostBar
                    width={w}
                    height={col.height ?? 12}
                    style={col.align === 'right' ? { marginLeft: 'auto' } : undefined}
                  />
                </td>
              )
            })}
          </tr>
        )
      })}
    </>
  )
}

export function GhostTableBlock({
  rows = 5,
  columns,
  tableClassName = 'modern-table fixed-table',
}: {
  rows?: number
  columns: GhostColumn[]
  tableClassName?: string
}) {
  return (
    <div className="table-responsive ghost-table-block" aria-busy="true" aria-label="Loading">
      <table className={tableClassName}>
        <tbody>
          <GhostTableRows rows={rows} columns={columns} />
        </tbody>
      </table>
    </div>
  )
}

export function GhostCardList({ count = 2 }: { count?: number }) {
  return (
    <div className="ghost-card-list" aria-busy="true" aria-label="Loading">
      {Array.from({ length: count }).map((_, i) => (
        <div key={i} className="ghost-card-item" aria-hidden="true">
          <div className="ghost-card-top">
            <GhostBar width={160} height={15} />
            <GhostBar width={68} height={22} radius={999} />
          </div>
          <GhostBar width={i % 2 === 0 ? '62%' : '48%'} height={11} />
          <div className="ghost-card-chips">
            <GhostBar width={74} height={20} radius={999} />
            <GhostBar width={88} height={20} radius={999} />
            <GhostBar width={64} height={20} radius={999} />
          </div>
        </div>
      ))}
    </div>
  )
}
