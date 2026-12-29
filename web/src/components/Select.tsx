import React, { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Check, ChevronDown, Search } from 'lucide-react'

export interface SelectOption {
  value: string
  label: string
  description?: string
  disabled?: boolean
  group?: string
}

export interface SelectProps {
  value: string
  onChange: (value: string) => void
  options: SelectOption[]
  placeholder?: string
  disabled?: boolean
  size?: 'md' | 'sm' | 'header'
  className?: string
  id?: string
  ariaLabel?: string
  title?: string
  align?: 'left' | 'right'
  searchable?: boolean
  prefix?: React.ReactNode
}

export default function Select({
  value,
  onChange,
  options,
  placeholder = 'Select…',
  disabled = false,
  size = 'md',
  className = '',
  id,
  ariaLabel,
  title,
  align = 'left',
  searchable,
  prefix,
}: SelectProps) {
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [activeIdx, setActiveIdx] = useState(-1)
  const [pos, setPos] = useState<{
    top: number
    left: number
    minWidth: number
    maxHeight: number
    openUp: boolean
  }>({ top: 0, left: 0, minWidth: 140, maxHeight: 280, openUp: false })

  const triggerRef = useRef<HTMLButtonElement>(null)
  const menuRef = useRef<HTMLDivElement>(null)
  const searchRef = useRef<HTMLInputElement>(null)
  const listRef = useRef<HTMLDivElement>(null)

  const showSearch = searchable ?? options.length >= 12

  const selected = useMemo(
    () => options.find((o) => o.value === value),
    [options, value],
  )

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return options
    return options.filter(
      (o) =>
        o.label.toLowerCase().includes(q) ||
        o.value.toLowerCase().includes(q) ||
        (o.description && o.description.toLowerCase().includes(q)),
    )
  }, [options, query])

  const updatePos = (measuredWidth?: number) => {
    const el = triggerRef.current
    if (!el) return
    const rect = el.getBoundingClientRect()
    const minW = Math.max(Math.round(rect.width), 120)
    const maxW = Math.min(360, window.innerWidth - 24)
    const menuW = measuredWidth ? Math.min(Math.round(measuredWidth), maxW) : minW
    const rowCount = Math.min(Math.max(options.length, 1), 8)
    const estH = rowCount * 36 + (showSearch ? 46 : 0) + 14
    const spaceBelow = window.innerHeight - rect.bottom - 12
    const spaceAbove = rect.top - 12
    const openUp = spaceBelow < Math.min(estH, 240) && spaceAbove > spaceBelow
    const maxHeight = Math.max(140, Math.min(280, (openUp ? spaceAbove : spaceBelow) - 8))

    // Stay inside the nearest panel/modal container as well as the viewport:
    // if a left-aligned menu would protrude past the container's right edge,
    // snap its right edge flush with the trigger's right edge.
    const container = el.closest('.modal-container, .panel, .app-chrome')
    const rightBound = container
      ? Math.min(container.getBoundingClientRect().right - 8, window.innerWidth - 12)
      : window.innerWidth - 12
    const leftBound = container
      ? Math.max(container.getBoundingClientRect().left + 8, 12)
      : 12

    let left = align === 'right' ? rect.right - menuW : rect.left
    if (left + menuW > rightBound) {
      left = rect.right - menuW
    }
    if (left + menuW > window.innerWidth - 12) {
      left = window.innerWidth - menuW - 12
    }
    if (left < leftBound) {
      left = Math.max(12, Math.min(rect.left, window.innerWidth - menuW - 12))
    }

    setPos({
      top: openUp ? rect.top - 6 : rect.bottom + 6,
      left,
      minWidth: minW,
      maxHeight,
      openUp,
    })
  }

  // Measure actual rendered menu width before paint so wider option labels
  // never push the menu outside its parent panel or viewport.
  useLayoutEffect(() => {
    if (!open || !menuRef.current) return
    const measured = Math.max(
      menuRef.current.getBoundingClientRect().width,
      menuRef.current.scrollWidth,
    )
    updatePos(measured)
  }, [open, filtered.length])

  useEffect(() => {
    if (!open) return
    setQuery('')
    const idx = options.findIndex((o) => o.value === value && !o.disabled)
    setActiveIdx(idx >= 0 ? idx : options.findIndex((o) => !o.disabled))

    if (showSearch) {
      requestAnimationFrame(() => searchRef.current?.focus())
    }

    const onDown = (e: MouseEvent) => {
      const t = e.target as Node
      if (triggerRef.current?.contains(t) || menuRef.current?.contains(t)) return
      setOpen(false)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation()
        setOpen(false)
        triggerRef.current?.focus()
      }
    }
    const onScroll = (e: Event) => {
      if (menuRef.current?.contains(e.target as Node)) return
      setOpen(false)
    }
    const onResize = () => setOpen(false)

    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey, true)
    window.addEventListener('scroll', onScroll, true)
    window.addEventListener('resize', onResize)
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKey, true)
      window.removeEventListener('scroll', onScroll, true)
      window.removeEventListener('resize', onResize)
    }
  }, [open])

  // Keep active highlight valid & visible when filtering or navigating
  useEffect(() => {
    if (!open) return
    if (activeIdx >= filtered.length) {
      setActiveIdx(filtered.findIndex((o) => !o.disabled))
    }
  }, [filtered, activeIdx, open])

  useEffect(() => {
    if (!open || activeIdx < 0) return
    const item = listRef.current?.querySelector<HTMLElement>(`[data-idx="${activeIdx}"]`)
    item?.scrollIntoView({ block: 'nearest' })
  }, [activeIdx, open])

  const moveHighlight = (dir: 1 | -1) => {
    if (!filtered.length) return
    let next = activeIdx
    for (let i = 0; i < filtered.length; i++) {
      next = (next + dir + filtered.length) % filtered.length
      if (!filtered[next].disabled) {
        setActiveIdx(next)
        return
      }
    }
  }

  const commit = (opt: SelectOption) => {
    if (opt.disabled) return
    onChange(opt.value)
    setOpen(false)
    triggerRef.current?.focus()
  }

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (disabled) return
    if (!open) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp' || e.key === 'Enter' || e.key === ' ') {
        e.preventDefault()
        setOpen(true)
      }
      return
    }
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      moveHighlight(1)
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      moveHighlight(-1)
    } else if (e.key === 'Home') {
      e.preventDefault()
      setActiveIdx(filtered.findIndex((o) => !o.disabled))
    } else if (e.key === 'End') {
      e.preventDefault()
      for (let i = filtered.length - 1; i >= 0; i--) {
        if (!filtered[i].disabled) {
          setActiveIdx(i)
          break
        }
      }
    } else if (e.key === 'Enter') {
      e.preventDefault()
      if (activeIdx >= 0 && filtered[activeIdx]) {
        commit(filtered[activeIdx])
      }
    } else if (e.key === 'Tab') {
      setOpen(false)
    }
  }

  const displayLabel = selected?.label ?? placeholder

  return (
    <div className={`cselect cselect-${size} ${className}`.trim()}>
      <button
        ref={triggerRef}
        id={id}
        type="button"
        role="combobox"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-label={ariaLabel}
        title={title ?? selected?.label}
        disabled={disabled}
        className={`cselect-trigger ${open ? 'open' : ''} ${!selected ? 'placeholder' : ''}`}
        onClick={() => !disabled && setOpen((o) => !o)}
        onKeyDown={handleKeyDown}
      >
        {prefix && <span className="cselect-prefix">{prefix}</span>}
        <span className="cselect-value">{displayLabel}</span>
        <ChevronDown size={size === 'sm' ? 13 : 14} className="cselect-chevron" />
      </button>

      {open &&
        createPortal(
          <div
            ref={menuRef}
            className={`cselect-menu ${pos.openUp ? 'open-up' : ''}`}
            style={{
              top: pos.top,
              left: pos.left,
              minWidth: pos.minWidth,
            }}
            onClick={(e) => e.stopPropagation()}
            onKeyDown={handleKeyDown}
          >
            {showSearch && (
              <div className="cselect-search-wrap">
                <Search size={13} className="cselect-search-icon" />
                <input
                  ref={searchRef}
                  type="text"
                  className="cselect-search-input"
                  placeholder="Filter options…"
                  value={query}
                  onChange={(e) => {
                    setQuery(e.target.value)
                    setActiveIdx(0)
                  }}
                />
              </div>
            )}
            <div
              ref={listRef}
              className="cselect-list"
              role="listbox"
              aria-label={ariaLabel}
              style={{ maxHeight: pos.maxHeight }}
            >
              {filtered.length === 0 ? (
                <div className="cselect-empty">No matching options</div>
              ) : (
                filtered.map((opt, idx) => {
                  const isSelected = opt.value === value
                  const isActive = idx === activeIdx
                  const prevGroup = idx > 0 ? filtered[idx - 1].group : undefined
                  const showGroup = Boolean(opt.group && opt.group !== prevGroup)
                  return (
                    <React.Fragment key={`${opt.value}-${idx}`}>
                      {showGroup && <div className="cselect-group-label">{opt.group}</div>}
                      <button
                        type="button"
                        role="option"
                        aria-selected={isSelected}
                        disabled={opt.disabled}
                        data-idx={idx}
                        className={`cselect-option${isSelected ? ' selected' : ''}${
                          isActive ? ' active' : ''
                        }`}
                        onMouseEnter={() => !opt.disabled && setActiveIdx(idx)}
                        onClick={() => commit(opt)}
                      >
                        <div className="cselect-option-main">
                          <span className="cselect-option-label">{opt.label}</span>
                          {opt.description && (
                            <span className="cselect-option-desc">{opt.description}</span>
                          )}
                        </div>
                        {isSelected && <Check size={14} className="cselect-check" />}
                      </button>
                    </React.Fragment>
                  )
                })
              )}
            </div>
          </div>,
          document.body,
        )}
    </div>
  )
}
