import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Check, Palette } from 'lucide-react'

export const PALETTE_STORAGE_KEY = 'blockerd.palette'
export const SCALE_STORAGE_KEY = 'blockerd.ui_scale'

export type UIScale = 'auto' | 'compact' | 'comfortable' | 'large'

const VALID_SCALES = new Set<UIScale>(['auto', 'compact', 'comfortable', 'large'])

const SCALE_OPTIONS: { id: UIScale; label: string; hint: string }[] = [
  { id: 'auto', label: 'Auto', hint: 'Adapts to screen width & Retina DPI' },
  { id: 'compact', label: 'Compact', hint: 'Dense layout (94%)' },
  { id: 'comfortable', label: 'Medium', hint: 'Comfortable reading (112%)' },
  { id: 'large', label: 'Large', hint: 'High-readability scale (122%)' },
]

export function loadSavedScale(): UIScale {
  try {
    const saved = localStorage.getItem(SCALE_STORAGE_KEY) as UIScale | null
    if (saved && VALID_SCALES.has(saved)) return saved
  } catch {
    // ignore storage errors
  }
  return 'auto'
}

export function applyScale(scale: UIScale): void {
  const clean: UIScale = VALID_SCALES.has(scale) ? scale : 'auto'
  if (clean === 'auto') {
    document.documentElement.removeAttribute('data-scale')
  } else {
    document.documentElement.setAttribute('data-scale', clean)
  }
  try {
    localStorage.setItem(SCALE_STORAGE_KEY, clean)
  } catch {
    // ignore storage errors
  }
}

export interface ThemePalette {
  id: string
  name: string
  tagline: string
  darkSwatches: [string, string, string, string] // [bg, allow, block, accent]
  lightSwatches: [string, string, string, string]
}

export const PALETTES: ThemePalette[] = [
  {
    id: 'midnight-sage',
    name: 'Midnight Sage',
    tagline: 'Default · Moody slate & soft sage',
    darkSwatches: ['#1b1e2b', '#cbd3ad', '#f9c5c7', '#c8ceee'],
    lightSwatches: ['#f4f5f9', '#528b82', '#c75165', '#6c7cd8'],
  },
  {
    id: 'nordic-frost',
    name: 'Nordic Frost',
    tagline: 'Arctic slate & glacier cyan',
    darkSwatches: ['#212836', '#a3be8c', '#bf616a', '#88c0d0'],
    lightSwatches: ['#f4f6fa', '#4c7a57', '#b54551', '#3b7ea1'],
  },
  {
    id: 'obsidian-emerald',
    name: 'Obsidian Emerald',
    tagline: 'OLED charcoal & crisp emerald',
    darkSwatches: ['#14161b', '#34d399', '#f87171', '#60a5fa'],
    lightSwatches: ['#f6f7f9', '#059669', '#dc2626', '#2563eb'],
  },
  {
    id: 'catppuccin-mocha',
    name: 'Catppuccin Mocha',
    tagline: 'Warm indigo & soft lavender',
    darkSwatches: ['#1e1e2e', '#a6e3a1', '#f38ba8', '#b4befe'],
    lightSwatches: ['#f5f6fa', '#40a02b', '#d20f39', '#7287fd'],
  },
  {
    id: 'warm-graphite',
    name: 'Warm Graphite',
    tagline: 'Espresso stone & warm sand gold',
    darkSwatches: ['#1f1d1a', '#84b59f', '#e07a7a', '#e6b980'],
    lightSwatches: ['#f8f7f4', '#3f7d67', '#c44d4d', '#b57a28'],
  },
  {
    id: 'oceanic-indigo',
    name: 'Oceanic Indigo',
    tagline: 'Twilight navy & seafoam teal',
    darkSwatches: ['#172038', '#5eead4', '#fb7185', '#818cf8'],
    lightSwatches: ['#f5f7fb', '#0d9488', '#e11d48', '#4f46e5'],
  },
  {
    id: 'tokyo-night',
    name: 'Tokyo Night',
    tagline: 'Neon twilight indigo & cobalt blue',
    darkSwatches: ['#1a1b26', '#9ece6a', '#f7768e', '#7aa2f7'],
    lightSwatches: ['#f4f5fa', '#4c6e30', '#c64343', '#2e7de9'],
  },
  {
    id: 'gruvbox',
    name: 'Gruvbox',
    tagline: 'Retro warm charcoal, olive & amber',
    darkSwatches: ['#282828', '#b8bb26', '#fb4934', '#83a598'],
    lightSwatches: ['#f8f6f0', '#79740e', '#cc241d', '#458588'],
  },
  {
    id: 'kanagawa',
    name: 'Kanagawa',
    tagline: 'Sumi ink & Hokusai spring wave',
    darkSwatches: ['#1f1f28', '#98bb6c', '#e46876', '#7e9cd8'],
    lightSwatches: ['#f7f6f1', '#6f894e', '#c84053', '#4d699b'],
  },
]

const VALID_IDS = new Set(PALETTES.map((p) => p.id))

export function loadSavedPalette(): string {
  try {
    const saved = localStorage.getItem(PALETTE_STORAGE_KEY)
    if (saved && VALID_IDS.has(saved)) return saved
  } catch {
    // ignore storage errors
  }
  return 'midnight-sage'
}

export function applyPalette(id: string): void {
  const clean = VALID_IDS.has(id) ? id : 'midnight-sage'
  if (clean === 'midnight-sage') {
    document.documentElement.removeAttribute('data-palette')
  } else {
    document.documentElement.setAttribute('data-palette', clean)
  }
  try {
    localStorage.setItem(PALETTE_STORAGE_KEY, clean)
  } catch {
    // ignore storage errors
  }
}

export default function ThemePalettePicker({ theme }: { theme: 'light' | 'dark' }) {
  const [open, setOpen] = useState(false)
  const [palette, setPalette] = useState<string>(() => loadSavedPalette())
  const [scale, setScale] = useState<UIScale>(() => loadSavedScale())
  const [pos, setPos] = useState<{ top: number; left: number }>({ top: 0, left: 0 })
  const btnRef = useRef<HTMLButtonElement>(null)
  const menuRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    applyPalette(palette)
  }, [palette])

  useEffect(() => {
    applyScale(scale)
  }, [scale])

  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => {
      const target = e.target as Node
      if (menuRef.current?.contains(target) || btnRef.current?.contains(target)) return
      setOpen(false)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false)
    }
    const onResize = () => setOpen(false)
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey)
    window.addEventListener('resize', onResize)
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKey)
      window.removeEventListener('resize', onResize)
    }
  }, [open])

  const toggle = () => {
    if (open) {
      setOpen(false)
      return
    }
    const el = btnRef.current
    if (el) {
      const rect = el.getBoundingClientRect()
      const menuW = Math.min(412, window.innerWidth - 24)
      const chromeRect = el.closest('.app-chrome')?.getBoundingClientRect()
      const maxRight = chromeRect ? chromeRect.right : window.innerWidth - 12
      const minLeft = chromeRect ? chromeRect.left : 12
      const left = Math.max(minLeft, Math.min(rect.right - menuW, maxRight - menuW))
      setPos({ top: rect.bottom + 8, left })
    }
    setOpen(true)
  }

  const activeObj = PALETTES.find((p) => p.id === palette) ?? PALETTES[0]

  return (
    <>
      <button
        ref={btnRef}
        type="button"
        className={`btn-icon-header ${open ? 'active' : ''}`}
        onClick={toggle}
        title={`Color Palette: ${activeObj.name}`}
        aria-label="Choose color palette"
        aria-haspopup="menu"
        aria-expanded={open}
      >
        <Palette size={16} />
      </button>

      {open &&
        createPortal(
          <div
            ref={menuRef}
            className="palette-popover"
            role="menu"
            style={{ top: pos.top, left: pos.left }}
          >
            <div className="palette-popover-head">
              <span className="palette-popover-title">Portal Palette</span>
              <span className="palette-popover-mode">
                {theme === 'dark' ? 'Dark' : 'Light'}
              </span>
            </div>
            <div className="palette-grid">
              {PALETTES.map((p) => {
                const swatches = theme === 'dark' ? p.darkSwatches : p.lightSwatches
                const isSelected = p.id === palette
                return (
                  <button
                    key={p.id}
                    type="button"
                    role="menuitemradio"
                    aria-checked={isSelected}
                    title={`${p.name} — ${p.tagline}`}
                    className={`palette-card ${isSelected ? 'active' : ''}`}
                    onClick={() => setPalette(p.id)}
                  >
                    <span
                      className="palette-card-preview"
                      style={{ backgroundColor: swatches[0] }}
                      aria-hidden="true"
                    >
                      <span className="palette-card-dots">
                        <span style={{ backgroundColor: swatches[1] }} />
                        <span style={{ backgroundColor: swatches[2] }} />
                        <span style={{ backgroundColor: swatches[3] }} />
                      </span>
                      {isSelected && (
                        <span className="palette-card-check">
                          <Check size={11} strokeWidth={3} />
                        </span>
                      )}
                    </span>
                    <span className="palette-card-name">{p.name}</span>
                  </button>
                )
              })}
            </div>
            <div className="palette-scale-section">
              <div className="palette-popover-head" style={{ borderBottom: 'none', paddingBottom: 0, marginBottom: 0 }}>
                <span className="palette-popover-title">Display Text Size</span>
                <span className="palette-popover-mode">
                  {SCALE_OPTIONS.find((o) => o.id === scale)?.label ?? 'Auto'}
                </span>
              </div>
              <div className="segmented-control palette-scale-control" role="radiogroup" aria-label="Display text size">
                {SCALE_OPTIONS.map((opt) => (
                  <button
                    key={opt.id}
                    type="button"
                    role="radio"
                    aria-checked={scale === opt.id}
                    title={opt.hint}
                    className={`segment-btn ${scale === opt.id ? 'active' : ''}`}
                    onClick={() => setScale(opt.id)}
                  >
                    {opt.label}
                  </button>
                ))}
              </div>
            </div>
          </div>,
          document.body,
        )}
    </>
  )
}
