import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Calendar, ChevronLeft, ChevronRight } from 'lucide-react'

interface DatePickerProps {
  value: string // YYYY-MM-DD or ''
  onChange: (val: string) => void
  maxDate?: Date
  placeholder?: string
  disabled?: boolean
}

const WEEKDAYS = ['Su', 'Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa']
const MONTHS = [
  'January', 'February', 'March', 'April', 'May', 'June',
  'July', 'August', 'September', 'October', 'November', 'December',
]

function toYMD(d: Date): string {
  const y = d.getFullYear()
  const m = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${y}-${m}-${day}`
}

function parseYMD(s: string): Date | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(s)
  if (!m) return null
  return new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]))
}

function formatDisplay(s: string): string {
  const d = parseYMD(s)
  if (!d) return ''
  return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' })
}

export default function DatePicker({
  value,
  onChange,
  maxDate,
  placeholder = 'Select cutoff date…',
  disabled = false,
}: DatePickerProps) {
  const today = new Date()
  const maxD = maxDate ?? new Date(today.getFullYear(), today.getMonth(), today.getDate())
  const maxYMD = toYMD(maxD)
  const todayYMD = toYMD(today)

  const initial = parseYMD(value) ?? maxD
  const [open, setOpen] = useState(false)
  const [viewYear, setViewYear] = useState(initial.getFullYear())
  const [viewMonth, setViewMonth] = useState(initial.getMonth())
  const [pos, setPos] = useState<{ top: number; left: number; openUp: boolean }>({
    top: 0,
    left: 0,
    openUp: false,
  })

  const triggerRef = useRef<HTMLButtonElement>(null)
  const popRef = useRef<HTMLDivElement>(null)

  const updatePos = () => {
    const el = triggerRef.current
    if (!el) return
    const rect = el.getBoundingClientRect()
    const popW = 282
    const estH = 312
    const spaceBelow = window.innerHeight - rect.bottom
    const openUp = spaceBelow < estH && rect.top > estH
    const left = Math.max(12, Math.min(rect.left, window.innerWidth - popW - 12))
    setPos({
      top: openUp ? rect.top - 8 : rect.bottom + 8,
      left,
      openUp,
    })
  }

  useEffect(() => {
    if (!open) return
    const d = parseYMD(value) ?? maxD
    setViewYear(d.getFullYear())
    setViewMonth(d.getMonth())
    updatePos()

    const onDown = (e: MouseEvent) => {
      const t = e.target as Node
      if (triggerRef.current?.contains(t) || popRef.current?.contains(t)) return
      setOpen(false)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation()
        setOpen(false)
      }
    }
    const onResize = () => setOpen(false)
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey, true)
    window.addEventListener('resize', onResize)
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKey, true)
      window.removeEventListener('resize', onResize)
    }
  }, [open])

  const prevMonth = () => {
    if (viewMonth === 0) {
      setViewYear((y) => y - 1)
      setViewMonth(11)
    } else {
      setViewMonth((m) => m - 1)
    }
  }

  const canGoNext =
    viewYear < maxD.getFullYear() ||
    (viewYear === maxD.getFullYear() && viewMonth < maxD.getMonth())

  const nextMonth = () => {
    if (!canGoNext) return
    if (viewMonth === 11) {
      setViewYear((y) => y + 1)
      setViewMonth(0)
    } else {
      setViewMonth((m) => m + 1)
    }
  }

  const firstWeekday = new Date(viewYear, viewMonth, 1).getDay()
  const daysInMonth = new Date(viewYear, viewMonth + 1, 0).getDate()
  const cells: (number | null)[] = [
    ...Array(firstWeekday).fill(null),
    ...Array.from({ length: daysInMonth }, (_, i) => i + 1),
  ]

  const pickDaysAgo = (days: number) => {
    const d = new Date(today.getFullYear(), today.getMonth(), today.getDate() - days)
    onChange(toYMD(d))
    setOpen(false)
  }

  return (
    <div className="date-picker-wrap">
      <button
        ref={triggerRef}
        type="button"
        className={`date-picker-trigger ${open ? 'open' : ''} ${value ? 'has-value' : ''}`}
        disabled={disabled}
        onClick={() => setOpen((o) => !o)}
        aria-haspopup="dialog"
        aria-expanded={open}
      >
        <Calendar size={14} className="date-picker-icon" />
        <span className="date-picker-text">{value ? formatDisplay(value) : placeholder}</span>
      </button>
      {value && !disabled && (
        <button
          type="button"
          className="clear-search-btn"
          aria-label="Clear date"
          onClick={(e) => {
            e.stopPropagation()
            onChange('')
          }}
        >
          ×
        </button>
      )}

      {open &&
        createPortal(
          <div
            ref={popRef}
            className={`date-picker-popover ${pos.openUp ? 'open-up' : ''}`}
            role="dialog"
            aria-label="Choose date"
            style={{ top: pos.top, left: pos.left }}
            onClick={(e) => e.stopPropagation()}
          >
            <div className="date-picker-head">
              <button
                type="button"
                className="date-picker-nav"
                onClick={prevMonth}
                aria-label="Previous month"
              >
                <ChevronLeft size={15} />
              </button>
              <span className="date-picker-month">
                {MONTHS[viewMonth]} {viewYear}
              </span>
              <button
                type="button"
                className="date-picker-nav"
                onClick={nextMonth}
                disabled={!canGoNext}
                aria-label="Next month"
              >
                <ChevronRight size={15} />
              </button>
            </div>

            <div className="date-picker-weekdays">
              {WEEKDAYS.map((w) => (
                <span key={w}>{w}</span>
              ))}
            </div>

            <div className="date-picker-grid">
              {cells.map((day, idx) => {
                if (day === null) {
                  return <span key={`e-${idx}`} className="date-picker-empty" />
                }
                const ymd = toYMD(new Date(viewYear, viewMonth, day))
                const isFuture = ymd > maxYMD
                const isSelected = ymd === value
                const isToday = ymd === todayYMD
                return (
                  <button
                    key={ymd}
                    type="button"
                    className={`date-picker-day ${isSelected ? 'selected' : ''} ${isToday ? 'today' : ''}`}
                    disabled={isFuture}
                    onClick={() => {
                      onChange(ymd)
                      setOpen(false)
                    }}
                  >
                    {day}
                  </button>
                )
              })}
            </div>

            <div className="date-picker-footer">
              <button type="button" className="date-picker-quick" onClick={() => pickDaysAgo(1)}>
                Yesterday
              </button>
              <button type="button" className="date-picker-quick" onClick={() => pickDaysAgo(7)}>
                7d ago
              </button>
              <button type="button" className="date-picker-quick" onClick={() => pickDaysAgo(30)}>
                30d ago
              </button>
            </div>
          </div>,
          document.body,
        )}
    </div>
  )
}
