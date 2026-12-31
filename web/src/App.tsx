import { useState, useEffect, useRef } from 'react'
import { createPortal } from 'react-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, token } from './api'
import Dashboard from './pages/Dashboard'
import QueryLog from './pages/QueryLog'
import Categories from './pages/Categories'
import Lists from './pages/Lists'
import Clients from './pages/Clients'
import Rules from './pages/Rules'
import Schedules from './pages/Schedules'
import AppsSafeSearch from './pages/AppsSafeSearch'
import DomainDebugger from './pages/DomainDebugger'
import Upstreams from './pages/Upstreams'
import LocalDNS from './pages/LocalDNS'
import EncryptedDNS from './pages/EncryptedDNS'
import Alerts from './pages/Alerts'
import CachePanel from './pages/CachePanel'
import MyRules from './pages/MyRules'
import Updates from './pages/Updates'
import Modal from './components/Modal'
import Select from './components/Select'
import ThemePalettePicker from './components/ThemePalettePicker'
import Transfer from './pages/Transfer'
import { proExt } from '@pro-ext'
import { useToast } from './components/Toast'
import { useTheme } from "./useTheme";
import {
  Shield,
  ShieldAlert,
  ShieldCheck,
  LayoutDashboard,
  Layers,
  ListFilter,
  Laptop,
  Server,
  SlidersHorizontal,
  Key,
  KeyRound,
  Pause,
  Play,
  Clock,
  User,
  CloudSync,
  Sun, 
  Moon,
  Sparkles,
  Crown,
  LogOut,
  Eye,
  AlertCircle,
  Settings,
  ChevronDown,
  Check,
  Globe,
  Database,
  SearchCode,
  Smartphone,
  Lock,
  Bell,
  ArrowUpCircle,
  Bot,
  X,
} from 'lucide-react'

const PAUSES: [string, number][] = [
  ['30 seconds', 30],
  ['1 minute', 60],
  ['5 minutes', 300],
  ['15 minutes', 900],
  ['30 minutes', 1800],
  ['1 hour', 3600],
  ['Until I resume', 0],
]

const ADMIN_TABS = [
  { id: 'Overview', label: 'Overview', icon: LayoutDashboard },
  { id: 'Query log', label: 'Query Log', icon: ListFilter },
  { id: 'Threat Intel', label: 'Threat Intel', icon: Sparkles },
  { id: 'Clients', label: 'Clients', icon: Laptop },
  { id: 'Filtering', label: 'Filtering', icon: Shield },
  { id: 'Settings', label: 'Settings', icon: Settings },
]

const FILTERING_SUBTABS = [
  { id: 'Categories', label: 'Categories', desc: 'One-click content feeds', icon: Layers },
  { id: 'Apps & safesearch', label: 'Apps & SafeSearch', desc: '1-click app blocks & SafeSearch', icon: Smartphone },
  { id: 'Blocklists', label: 'Blocklists', desc: 'Host list subscriptions', icon: ShieldAlert },
  { id: 'Allow & deny', label: 'Allow & Deny', desc: 'Custom domain rules', icon: SlidersHorizontal },
  { id: 'Schedules', label: 'Schedules', desc: 'Bedtime & focus profiles', icon: Clock },
  { id: 'Domain debugger', label: 'Domain Debugger', desc: 'Trace why a domain is blocked', icon: SearchCode },
] as const

const SETTINGS_SUBTABS = [
  { id: 'Upstream DNS', label: 'Upstream DNS', desc: 'Resolvers & DoH order', icon: Server },
  { id: 'Local DNS', label: 'Local DNS', desc: 'Custom host records & LAN', icon: Globe },
  { id: 'Encrypted DNS', label: 'Encrypted DNS', desc: 'DoT, DoH & Apple profiles', icon: Lock },
  { id: 'Alerts', label: 'Alert Webhooks', desc: 'Slack, Discord, ntfy & Gotify', icon: Bell },
  { id: 'DNS cache', label: 'DNS Cache', desc: 'Inspect & purge cached records', icon: Database },
  { id: 'SSO & Access', label: 'SSO & Access', desc: 'OIDC, SAML & roles', icon: KeyRound },
  { id: 'MCP Server', label: 'MCP Server', desc: 'AI agents & automation', icon: Bot },
  { id: 'Backup & restore', label: 'Backup & Restore', desc: 'Export & import config', icon: CloudSync },
  { id: 'Updates', label: 'Updates', desc: 'Version & release checks', icon: ArrowUpCircle },
] as const

const CLIENT_TABS = [
  { id: 'My queries', label: 'My queries', icon: ListFilter },
  { id: 'Threat Intel', label: 'Threat Intel', icon: Sparkles },
  { id: 'My rules', label: 'My rules', icon: ShieldCheck },
]

export default function App() {
  const { theme, toggleTheme } = useTheme();
  const qc = useQueryClient()
  const toast = useToast()
  const me = useQuery({ queryKey: ['me'], queryFn: api.me, retry: false })
  const authInfo = useQuery({ queryKey: ['auth-info'], queryFn: api.authInfo, retry: false })
  const proAvailable = proExt.proEnabled && authInfo.data?.pro_available !== false
  const lic = useQuery({ queryKey: ['license'], queryFn: api.license, enabled: !!me.data && proAvailable })
  const admin = me.data?.role === 'admin'
  const readOnly = me.data?.role === 'readonly'
  const portalUser = admin || readOnly
  const upd = useQuery({
    queryKey: ['update-status'],
    queryFn: api.updateStatus,
    enabled: !!me.data && portalUser,
    staleTime: 60 * 60 * 1000,
    retry: false,
  })
  const [dismissedUpdate, setDismissedUpdate] = useState<string>(() => {
    try {
      return localStorage.getItem('blockerd.update.dismissed') ?? ''
    } catch {
      return ''
    }
  })
  const showUpdatePill =
    portalUser &&
    !!upd.data?.update_available &&
    !!upd.data?.latest_version &&
    dismissedUpdate !== upd.data.latest_version
  const dismissUpdate = (ver: string) => {
    setDismissedUpdate(ver)
    try {
      localStorage.setItem('blockerd.update.dismissed', ver)
    } catch {
      // ignore storage errors
    }
  }
  const clearDismissedUpdate = () => {
    setDismissedUpdate('')
    try {
      localStorage.removeItem('blockerd.update.dismissed')
    } catch {
      // ignore storage errors
    }
  }
  const standalone = me.data?.mode === 'standalone'
  const proLicensed = proAvailable && !!lic.data?.licensed
  const tabs = portalUser
    ? ADMIN_TABS.filter((t) => !(standalone && t.id === 'Clients') && (proAvailable || t.id !== 'Threat Intel'))
    : CLIENT_TABS.filter((t) => (proAvailable && proLicensed) || t.id !== 'Threat Intel')

  const settingsSubTabs = SETTINGS_SUBTABS.filter((st) => {
    if (st.id === 'SSO & Access') return proAvailable && admin && !standalone
    if (st.id === 'MCP Server') return proAvailable && admin
    if (st.id === 'Backup & restore') return admin
    return true
  })

  const [chosen, setChosen] = useState('')
  const [filteringSub, setFilteringSub] = useState<string>('Categories')
  const [settingsSub, setSettingsSub] = useState<string>('Upstream DNS')
  const [openMenu, setOpenMenu] = useState<'Filtering' | 'Settings' | null>(null)
  const [menuPos, setMenuPos] = useState<{ top: number; left: number }>({ top: 0, left: 0 })
  const filteringBtnRef = useRef<HTMLButtonElement>(null)
  const settingsBtnRef = useRef<HTMLButtonElement>(null)
  const dropdownRef = useRef<HTMLDivElement>(null)

  const tab = tabs.some((t) => t.id === chosen) ? chosen : tabs[0].id
  const activeSettingsSub = settingsSubTabs.some((st) => st.id === settingsSub)
    ? settingsSub
    : settingsSubTabs[0]?.id ?? 'Upstream DNS'

  useEffect(() => {
    if (!openMenu) return
    const onDocDown = (e: MouseEvent) => {
      const target = e.target as Node
      if (
        dropdownRef.current?.contains(target) ||
        filteringBtnRef.current?.contains(target) ||
        settingsBtnRef.current?.contains(target)
      ) {
        return
      }
      setOpenMenu(null)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpenMenu(null)
    }
    const onClose = () => setOpenMenu(null)
    document.addEventListener('mousedown', onDocDown)
    document.addEventListener('keydown', onKey)
    window.addEventListener('resize', onClose)
    return () => {
      document.removeEventListener('mousedown', onDocDown)
      document.removeEventListener('keydown', onKey)
      window.removeEventListener('resize', onClose)
    }
  }, [openMenu])

  const toggleGroupMenu = (group: 'Filtering' | 'Settings', btn: HTMLButtonElement | null) => {
    if (group === 'Settings' && settingsSubTabs.length <= 1) {
      setOpenMenu(null)
      setChosen('Settings')
      return
    }
    if (openMenu === group) {
      setOpenMenu(null)
      return
    }
    if (btn) {
      const rect = btn.getBoundingClientRect()
      const menuW = 264
      const chromeRect = btn.closest('.app-chrome')?.getBoundingClientRect()
      const minLeft = chromeRect ? chromeRect.left : 12
      const maxRight = chromeRect ? chromeRect.right : window.innerWidth - 12
      const idealLeft = group === 'Settings' ? maxRight - menuW : rect.left
      const left = Math.max(minLeft, Math.min(idealLeft, maxRight - menuW))
      const top = (chromeRect ? chromeRect.bottom : rect.bottom) + 4
      setMenuPos({ top, left })
    }
    setOpenMenu(group)
  }
  const [pause, setPause] = useState(300)
  const [queryLogSearch, setQueryLogSearch] = useState('')
  const [queryLogClient, setQueryLogClient] = useState('')
  const [showTokenModal, setShowTokenModal] = useState(false)
  const [showLicenseModal, setShowLicenseModal] = useState(false)
  const [tokenInput, setTokenInput] = useState(token())
  const [ssoError, setSsoError] = useState<string>(() => {
    const params = new URLSearchParams(window.location.search)
    return params.get('sso_error') ?? ''
  })

  useEffect(() => {
    const params = new URLSearchParams(window.location.search)
    if (params.has('sso_error')) {
      params.delete('sso_error')
      const qs = params.toString()
      window.history.replaceState({}, '', window.location.pathname + (qs ? `?${qs}` : ''))
    }
  }, [])

  // Admins & Read-Only view global blocking; a client token views/pauses only itself.
  const state = useQuery({
    queryKey: ['blocking', portalUser],
    enabled: !!me.data,
    queryFn: () => api.blocking(!portalUser),
    refetchInterval: 15000,
  })

  const toggle = useMutation({
    mutationFn: (v: { on: boolean; seconds?: number }) =>
      api.setBlocking(v.on, v.seconds ?? 0, !admin),
    onSuccess: (_, vars) => {
      qc.invalidateQueries({ queryKey: ['blocking'] })
      if (vars.on) {
        toast.success(`Protection resumed for ${admin ? 'all devices' : 'this device'}`)
      } else {
        const dur = PAUSES.find(([, s]) => s === vars.seconds)?.[0] ?? 'custom duration'
        toast.info(`Protection paused (${dur}) for ${admin ? 'all devices' : 'this device'}`)
      }
    },
    onError: (err: Error) => {
      toast.error(err.message || 'Failed to toggle protection')
    },
  })

  const on = state.data?.enabled ?? true
  const until = state.data?.until ?? 0
  const who = admin ? 'everyone' : 'this device'

  // Countdown timer for pause
  const [secondsRemaining, setSecondsRemaining] = useState<number | null>(null)
  useEffect(() => {
    if (on || !until) {
      setSecondsRemaining(null)
      return
    }
    const updateCountdown = () => {
      const diff = Math.max(0, Math.round((until - Date.now()) / 1000))
      setSecondsRemaining(diff)
      if (diff === 0) {
        qc.invalidateQueries({ queryKey: ['blocking'] })
      }
    }
    updateCountdown()
    const interval = setInterval(updateCountdown, 1000)
    return () => clearInterval(interval)
  }, [on, until, qc])

  const formatCountdown = (secs: number) => {
    const mins = Math.floor(secs / 60)
    const remSecs = secs % 60
    return `${mins.toString().padStart(2, '0')}:${remSecs.toString().padStart(2, '0')}`
  }

  const handleNavigate = (targetTab: string, filter?: { search?: string; client?: string }) => {
    if (filter?.search !== undefined) {
      setQueryLogSearch(filter.search)
      if (filter.client === undefined) setQueryLogClient('')
    }
    if (filter?.client !== undefined) {
      setQueryLogClient(filter.client)
      if (filter.search === undefined) setQueryLogSearch('')
    }
    if (FILTERING_SUBTABS.some((s) => s.id === targetTab)) {
      setFilteringSub(targetTab)
      setChosen('Filtering')
      return
    }
    if (SETTINGS_SUBTABS.some((s) => s.id === targetTab)) {
      setSettingsSub(targetTab)
      setChosen('Settings')
      return
    }
    setChosen(targetTab)
  }

  const saveToken = () => {
    localStorage.setItem('blocker-token', tokenInput.trim())
    setShowTokenModal(false)
    toast.success('Token saved. Reloading page…')
    setTimeout(() => location.reload(), 300)
  }

  const clearToken = () => {
    localStorage.removeItem('blocker-token')
    setTokenInput('')
    setShowTokenModal(false)
    toast.info('Token removed. Reloading…')
    setTimeout(() => location.reload(), 300)
  }

  const signOutSSO = async () => {
    try {
      await api.logout()
    } catch {
      // ignore network error on logout
    }
    localStorage.removeItem('blocker-token')
    location.reload()
  }

  const tokenModal = (
    <Modal
      isOpen={showTokenModal}
      onClose={() => setShowTokenModal(false)}
      title="API Authentication Token"
    >
      <div className="token-modal-content">
        <p className="modal-description">
          BlockerD uses a bearer token for administrative access. Enter your daemon or client token
          below:
        </p>
        <div className="input-group">
          <input
            type="password"
            className="form-input"
            placeholder="Paste token here…"
            value={tokenInput}
            onChange={(e) => setTokenInput(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && tokenInput.trim()) saveToken()
            }}
          />
        </div>
        <div className="modal-actions">
          {token() && (
            <button className="btn btn-ghost" onClick={clearToken}>
              Clear Token (Sign Out)
            </button>
          )}
          <button className="btn btn-secondary" onClick={() => setShowTokenModal(false)}>
            Cancel
          </button>
          <button className="btn btn-primary" onClick={saveToken}>
            Save & Apply
          </button>
        </div>
      </div>
    </Modal>
  )

  if (!me.data) {
    if (me.isLoading) {
      return (
        <div className="shell">
          <div className="loading-container">
            <div className="loading-spinner" />
            <p className="loading-text">Connecting to BlockerD server…</p>
          </div>
        </div>
      )
    }
    const info = authInfo.data
    const showSSO = !!info?.sso_enabled
    const showTokenBox = info ? info.allow_token_login || !showSSO : true
    return (
      <div className="login-shell">
        <div className="login-card">
          <div className="login-brand">
            <div className="brand-logo">
              <Shield size={24} className="shield-icon" />
            </div>
            <div>
              <h1>BlockerD</h1>
              <p>Admin Portal Sign-In</p>
            </div>
          </div>

          {ssoError && (
            <div className="login-error">
              <AlertCircle size={15} style={{ flexShrink: 0, marginTop: 1 }} />
              <span>{ssoError}</span>
            </div>
          )}

          {showSSO && (
            <button
              type="button"
              className="btn btn-primary login-sso-btn"
              onClick={() => {
                setSsoError('')
                window.location.href = '/api/auth/login'
              }}
            >
              <KeyRound size={16} />
              <span>Sign in with {info?.provider_name || 'SSO'}</span>
            </button>
          )}

          {showSSO && showTokenBox && (
            <div className="login-divider">
              <span>or sign in with API token</span>
            </div>
          )}

          {showTokenBox && (
            <div className="login-token-form">
              <input
                type="password"
                className="form-input"
                placeholder="Paste admin or client API token…"
                value={tokenInput}
                onChange={(e) => setTokenInput(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && tokenInput.trim()) saveToken()
                }}
              />
              <button
                type="button"
                className={`btn ${showSSO ? 'btn-secondary' : 'btn-primary'}`}
                disabled={!tokenInput.trim()}
                onClick={saveToken}
              >
                <Key size={14} />
                <span>Sign In with Token</span>
              </button>
              {token() && (
                <button type="button" className="btn btn-sm btn-ghost" onClick={clearToken}>
                  Clear saved token
                </button>
              )}
            </div>
          )}

          {!info && (
            <p className="hint" style={{ fontSize: 12, textAlign: 'center', marginTop: 10 }}>
              Unable to reach BlockerD DNS daemon. Verify the service is running and try again.
            </p>
          )}
        </div>
      </div>
    )
  }

  return (
    <div className="shell">
      <header className="app-chrome">
        <div className="app-header">
          <div className="brand-group">
            <div className="brand-logo">
              <Shield size={20} className="shield-icon" />
            </div>
          <div>
            <div className="brand-name">BlockerD</div>
            <div className="brand-badge">
              {admin
                ? standalone
                  ? 'Standalone'
                  : 'Server Console'
                : readOnly
                  ? 'Read-Only Console'
                  : 'Client Mode'}
            </div>
          </div>
        </div>

        {/* Protection Status Banner Pill */}
        <div className="status-pill-container">
          {on ? (
            <div className="status-badge status-badge-active" title="DNS filtering active">
              <span className="pulse-dot active" />
              <span className="status-text">Protected</span>
            </div>
          ) : (
            <div className="status-badge status-badge-paused" title="DNS filtering paused">
              <span className="pulse-dot paused" />
              <span className="status-text">
                Paused
                {secondsRemaining !== null && secondsRemaining > 0
                  ? ` (${formatCountdown(secondsRemaining)})`
                  : ''}
              </span>
            </div>
          )}

          {/* Quick Pause / Resume Action (hidden for Read-Only viewers) */}
          {!readOnly && (
            <div className="pause-controls">
              {on ? (
                <>
                  <Select
                    size="header"
                    ariaLabel="Pause duration"
                    prefix={<Clock size={13} />}
                    className="pause-select-wrap"
                    value={String(pause)}
                    onChange={(v) => setPause(Number(v))}
                    options={PAUSES.map(([label, sec]) => ({
                      value: String(sec),
                      label,
                    }))}
                  />
                  <button
                    className="btn btn-pause"
                    disabled={toggle.isPending}
                    onClick={() => toggle.mutate({ on: false, seconds: pause })}
                    title={`Pause blocking for ${who}`}
                  >
                    <Pause size={13} />
                    <span>Pause</span>
                  </button>
                </>
              ) : (
                <button
                  className="btn btn-resume"
                  disabled={toggle.isPending}
                  onClick={() => toggle.mutate({ on: true })}
                  title={`Resume blocking for ${who}`}
                >
                  <Play size={13} />
                  <span>Resume Now</span>
                </button>
              )}
            </div>
          )}
        </div>

        {/* User / Token action button */}
        <div className="header-actions">
          {me.data.user && (
            <span
              className="sso-user-pill"
              title={`${me.data.user.email} · Groups: ${(me.data.user.groups ?? []).join(', ') || 'none'}`}
            >
              <User size={13} />
              <span>{me.data.user.name || me.data.user.email}</span>
              <span className={`badge ${readOnly ? 'badge-neutral' : 'badge-allow'}`}>
                {readOnly ? 'Read-Only' : 'Admin'}
              </span>
            </span>
          )}
          {!portalUser && me.data.client && (
            <span className="client-tag" title={`Client ID: ${me.data.client.id}`}>
              <User size={13} />
              <span>{me.data.client.name}</span>
            </span>
          )}
          {showUpdatePill && upd.data?.latest_version && (
            <div className="update-header-pill" title={`BlockerD v${upd.data.latest_version} is available`}>
              <button
                type="button"
                className="update-pill-main"
                onClick={() => {
                  setSettingsSub('Updates')
                  setChosen('Settings')
                  setOpenMenu(null)
                }}
              >
                <ArrowUpCircle size={13} />
                <span>Update v{upd.data.latest_version}</span>
              </button>
              <button
                type="button"
                className="update-pill-dismiss"
                onClick={() => dismissUpdate(upd.data!.latest_version!)}
                title="Dismiss for this version"
                aria-label="Dismiss update notification"
              >
                <X size={12} />
              </button>
            </div>
          )}
          {proAvailable && (() => {
            const isTrial = !!lic.data?.is_trial && proLicensed
            const days = lic.data?.days_remaining ?? 0
            const expiring = proLicensed && days > 0 && (isTrial ? days <= 2 : days <= 14)
            const pillClass = !proLicensed
              ? 'pro-header-pill'
              : expiring
                ? 'pro-header-pill expiring'
                : isTrial
                  ? 'pro-header-pill trial'
                  : 'pro-header-pill active'
            const label = !proLicensed
              ? 'Upgrade'
              : isTrial
                ? `Trial${days > 0 ? ` · ${days}d` : ''}`
                : expiring
                  ? `PRO · ${days}d`
                  : 'PRO'
            return (
              <button
                className={pillClass}
                onClick={() => setShowLicenseModal(true)}
                title={
                  isTrial
                    ? `BlockerD Pro 7-Day Trial (${days}d left) — click to manage or upgrade`
                    : proLicensed
                      ? 'Manage BlockerD Pro License'
                      : 'Start 7-Day Free Trial or Redeem Pro License'
                }
              >
                <Crown size={13} />
                <span>{label}</span>
              </button>
            )
          })()}
          {/* Color Palette Picker */}
          <ThemePalettePicker theme={theme} />
          {/* Theme Toggle Button */}
          <button
            className="btn-icon-header"
            onClick={toggleTheme}
            title={`Switch to ${theme === 'dark' ? 'Light' : 'Dark'} Mode`}
            aria-label="Toggle color theme"
          >
            {theme === 'dark' ? <Sun size={16} /> : <Moon size={16} />}
          </button>
          {me.data.auth === 'sso' ? (
            <button
              className="btn-icon-header"
              onClick={signOutSSO}
              title="Sign Out"
              aria-label="Sign Out"
            >
              <LogOut size={16} />
            </button>
          ) : (
            <button
              className="btn-icon-header"
              onClick={() => setShowTokenModal(true)}
              title="API Token Settings"
              aria-label="API Token Settings"
            >
              <Key size={16} />
            </button>
          )}
        </div>
        </div>

        {/* Main Tab Navigation */}
        <nav className="main-nav" role="tablist">
        {tabs.map((t) => {
          const IconComponent = t.icon
          const isActive = t.id === tab
          const isGroup = t.id === 'Filtering' || (t.id === 'Settings' && settingsSubTabs.length > 1)
          const isOpen = openMenu === t.id
          const activeSubLabel =
            t.id === 'Filtering' && isActive
              ? FILTERING_SUBTABS.find((s) => s.id === filteringSub)?.label
              : t.id === 'Settings' && isActive && settingsSubTabs.length > 1
                ? settingsSubTabs.find((s) => s.id === activeSettingsSub)?.label
                : undefined
          return (
            <button
              key={t.id}
              ref={t.id === 'Filtering' ? filteringBtnRef : t.id === 'Settings' ? settingsBtnRef : undefined}
              role="tab"
              aria-selected={isActive}
              aria-haspopup={isGroup ? 'menu' : undefined}
              aria-expanded={isGroup ? isOpen : undefined}
              className={`nav-tab ${isActive ? 'active' : ''} ${isOpen ? 'menu-open' : ''}`}
              onClick={(e) => {
                if (t.id === 'Filtering' || t.id === 'Settings') {
                  toggleGroupMenu(t.id, e.currentTarget)
                  return
                }
                setOpenMenu(null)
                if (t.id === 'Query log' || t.id === 'My queries') {
                  setQueryLogSearch('')
                  setQueryLogClient('')
                }
                setChosen(t.id)
              }}
            >
              <IconComponent size={15} className="nav-tab-icon" />
              <span>
                {t.label}
                {activeSubLabel && <span className="nav-sub-active"> · {activeSubLabel}</span>}
              </span>
              {isGroup && <ChevronDown size={13} className={`nav-caret ${isOpen ? 'open' : ''}`} />}
            </button>
          )
        })}
        </nav>
      </header>

      {openMenu &&
        createPortal(
          <div
            ref={dropdownRef}
            className="nav-dropdown"
            role="menu"
            style={{ top: menuPos.top, left: menuPos.left }}
          >
            <div className="nav-dropdown-heading">{openMenu}</div>
            {(openMenu === 'Filtering' ? FILTERING_SUBTABS : settingsSubTabs).map((st) => {
              const SubIcon = st.icon
              const isSelected =
                tab === openMenu &&
                (openMenu === 'Filtering' ? filteringSub === st.id : activeSettingsSub === st.id)
              return (
                <button
                  key={st.id}
                  type="button"
                  role="menuitem"
                  className={`nav-dropdown-item ${isSelected ? 'active' : ''}`}
                  onClick={() => {
                    if (openMenu === 'Filtering') {
                      setFilteringSub(st.id)
                      setChosen('Filtering')
                    } else {
                      setSettingsSub(st.id)
                      setChosen('Settings')
                    }
                    setOpenMenu(null)
                  }}
                >
                  <span className="nav-dropdown-icon">
                    <SubIcon size={15} />
                  </span>
                  <span className="nav-dropdown-text">
                    <span className="nav-dropdown-title">
                      {st.label}
                      {(st.id === 'SSO & Access' || st.id === 'MCP Server') && !proLicensed && (
                        <span className="sub-nav-pro">PRO</span>
                      )}
                    </span>
                    <span className="nav-dropdown-desc">{st.desc}</span>
                  </span>
                  {isSelected && <Check size={14} className="nav-dropdown-check" />}
                </button>
              )
            })}
          </div>,
          document.body,
        )}

      {readOnly && (
        <div className="readonly-banner">
          <Eye size={14} />
          <span>
            Signed in with <strong>Read-Only</strong> role — you can view dashboards, queries, clients,
            categories, and rules, but changes are disabled.
          </span>
        </div>
      )}

      {/* Main Content Area */}
      <main className="main-content">
        <div key={`${tab}:${filteringSub}:${activeSettingsSub}`} className="view-fade">
          {tab === 'Overview' && <Dashboard onNavigate={handleNavigate} />}
          {(tab === 'Query log' || tab === 'My queries') && (
            <QueryLog
              initialSearch={queryLogSearch}
              initialClient={queryLogClient}
              license={lic.data}
              proAvailable={proAvailable}
              readOnly={readOnly}
              isClient={me.data?.role === 'client'}
              onOpenUpgrade={() => setShowLicenseModal(true)}
            />
          )}
          {tab === 'Threat Intel' && proAvailable && proExt.ThreatIntel && (
            <proExt.ThreatIntel
              license={lic.data}
              admin={admin}
              onOpenLicenseModal={() => setShowLicenseModal(true)}
            />
          )}
          {tab === 'Clients' && !standalone && <Clients readOnly={readOnly} />}

          {tab === 'Filtering' && filteringSub === 'Categories' && (
            <Categories standalone={standalone} readOnly={readOnly} />
          )}
          {tab === 'Filtering' && filteringSub === 'Apps & safesearch' && (
            <AppsSafeSearch standalone={standalone} readOnly={readOnly} />
          )}
          {tab === 'Filtering' && filteringSub === 'Blocklists' && <Lists readOnly={readOnly} />}
          {tab === 'Filtering' && filteringSub === 'Allow & deny' && (
            <Rules standalone={standalone} readOnly={readOnly} />
          )}
          {tab === 'Filtering' && filteringSub === 'Schedules' && (
            <Schedules standalone={standalone} readOnly={readOnly} />
          )}
          {tab === 'Filtering' && filteringSub === 'Domain debugger' && (
            <DomainDebugger standalone={standalone} readOnly={readOnly} admin={admin} />
          )}

          {tab === 'Settings' && activeSettingsSub === 'Upstream DNS' && (
            <Upstreams serverMode={!standalone} onNavigate={handleNavigate} />
          )}
          {tab === 'Settings' && activeSettingsSub === 'Local DNS' && <LocalDNS readOnly={readOnly} />}
          {tab === 'Settings' && activeSettingsSub === 'Encrypted DNS' && (
            <EncryptedDNS readOnly={readOnly} />
          )}
          {tab === 'Settings' && activeSettingsSub === 'Alerts' && <Alerts readOnly={readOnly} />}
          {tab === 'Settings' && activeSettingsSub === 'DNS cache' && <CachePanel readOnly={readOnly} />}
          {tab === 'Settings' && activeSettingsSub === 'SSO & Access' && proAvailable && proExt.SSO && admin && !standalone && (
            <proExt.SSO license={lic.data} onOpenLicenseModal={() => setShowLicenseModal(true)} />
          )}
          {tab === 'Settings' && activeSettingsSub === 'MCP Server' && proAvailable && proExt.MCP && admin && (
            <proExt.MCP license={lic.data} onOpenLicenseModal={() => setShowLicenseModal(true)} />
          )}
          {tab === 'Settings' && activeSettingsSub === 'Backup & restore' && admin && <Transfer />}
          {tab === 'Settings' && activeSettingsSub === 'Updates' && (
            <Updates readOnly={readOnly} onClearDismissed={clearDismissedUpdate} />
          )}

          {tab === 'My rules' && <MyRules />}
        </div>
      </main>

      {/* License Modal */}
      {proAvailable && proExt.LicenseModal && (
        <proExt.LicenseModal
          isOpen={showLicenseModal}
          onClose={() => setShowLicenseModal(false)}
          license={lic.data}
          admin={admin}
        />
      )}

      {/* Token Modal */}
      {tokenModal}
    </div>
  )
}
