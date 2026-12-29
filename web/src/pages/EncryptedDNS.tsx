import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import Select from '../components/Select'
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  ChevronDown,
  Copy,
  Download,
  Globe,
  Info,
  Lock,
  RefreshCw,
  Save,
  ShieldCheck,
  Smartphone,
} from 'lucide-react'
import { api, EncryptedCertMode, EncryptedDNSConfig, PQMode } from '../api'
import { useToast } from '../components/Toast'
import { copyToClipboard } from '../utils/clipboard'

const EMPTY_CFG: EncryptedDNSConfig = {
  hostname: '',
  doh_enabled: false,
  doh_addr: ':8443',
  doh_port: 0,
  doh_trust_xff: false,
  dot_enabled: false,
  dot_addr: ':853',
  dot_port: 0,
  cert_mode: 'selfsigned',
  cert_file: '',
  key_file: '',
  cert_pem: '',
  key_pem: '',
  autocert_domain: '',
  pq_mode: 'hybrid',
}

type MainView = 'config' | 'connect'
type DevicePlatform = 'apple' | 'android' | 'browsers'

export default function EncryptedDNS({ readOnly = false }: { readOnly?: boolean }) {
  const qc = useQueryClient()
  const toast = useToast()

  const statusQ = useQuery({
    queryKey: ['encrypted-dns'],
    queryFn: api.encryptedDNS,
    refetchInterval: 15000,
  })

  const [view, setView] = useState<MainView>('config')
  const [platform, setPlatform] = useState<DevicePlatform>('apple')
  const [cfg, setCfg] = useState<EncryptedDNSConfig>(EMPTY_CFG)
  const [hydrated, setHydrated] = useState(false)
  const [showDohAdv, setShowDohAdv] = useState(false)
  const [showDotAdv, setShowDotAdv] = useState(false)

  // Apple .mobileconfig builder options
  const [mcProto, setMcProto] = useState<'doh' | 'dot'>('doh')
  const [mcName, setMcName] = useState('BlockerD Encrypted DNS')
  const [mcSSIDs, setMcSSIDs] = useState('')
  const [mcServerIPs, setMcServerIPs] = useState('')
  const [mcIncludeCert, setMcIncludeCert] = useState(false)
  const [copiedKey, setCopiedKey] = useState<string | null>(null)

  useEffect(() => {
    if (!statusQ.data || hydrated) return
    const d = statusQ.data
    setCfg({
      ...EMPTY_CFG,
      ...d.config,
      key_pem: '',
    })
    setMcProto(d.config.doh_enabled || !d.config.dot_enabled ? 'doh' : 'dot')
    if (d.config.doh_port > 0 || d.config.doh_trust_xff) setShowDohAdv(true)
    if (d.config.dot_port > 0) setShowDotAdv(true)
    if (d.server_ips?.length && !mcServerIPs) {
      setMcServerIPs(d.server_ips[0])
    }
    if (d.cert?.self_signed) {
      setMcIncludeCert(true)
    }
    setHydrated(true)
  }, [statusQ.data, hydrated, mcServerIPs])

  const saveMut = useMutation({
    mutationFn: () => api.setEncryptedDNS(cfg),
    onSuccess: (res) => {
      qc.setQueryData(['encrypted-dns'], res)
      setCfg({ ...res.config, key_pem: '' })
      toast.success('Encrypted DNS settings applied live')
    },
    onError: (e: Error) => toast.error(e.message || 'Failed to apply Encrypted DNS settings'),
  })

  const genCertMut = useMutation({
    mutationFn: () => api.generateSelfSignedCert(cfg.hostname.trim()),
    onSuccess: (info) => {
      qc.invalidateQueries({ queryKey: ['encrypted-dns'] })
      setMcIncludeCert(true)
      toast.success(`Generated 10-year certificate for ${info.subject || 'local server'}`)
    },
    onError: (e: Error) => toast.error(e.message || 'Failed to generate certificate'),
  })

  const downloadProfileMut = useMutation({
    mutationFn: () =>
      api.downloadMobileConfig({
        protocol: mcProto,
        hostname: cfg.hostname.trim() || statusQ.data?.config.hostname || undefined,
        doh_url: statusQ.data?.doh_url || undefined,
        name: mcName.trim() || undefined,
        ssids: mcSSIDs.trim() || undefined,
        server_ips: mcServerIPs.trim() || undefined,
        include_cert: mcIncludeCert,
      }),
    onSuccess: ({ blob, filename }) => {
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = filename
      a.click()
      URL.revokeObjectURL(url)
      toast.success(`Downloaded ${filename}`)
    },
    onError: (e: Error) => toast.error(e.message || 'Failed to generate .mobileconfig'),
  })

  const copyText = async (key: string, val: string, label: string) => {
    if (!val) return
    const ok = await copyToClipboard(val)
    if (ok) {
      setCopiedKey(key)
      setTimeout(() => setCopiedKey((cur) => (cur === key ? null : cur)), 1800)
      toast.success(`Copied ${label} to clipboard`)
    } else {
      toast.error(`Could not copy ${label} — please copy manually`)
    }
  }

  const st = statusQ.data
  const cert = st?.cert
  const pqc = st?.pqc
  const dohURL = st?.doh_url || (cfg.hostname ? `https://${cfg.hostname}:8443/dns-query` : '')
  const dotHost = st?.dot_host || cfg.hostname || ''
  const anyRunning = !!(st?.doh_running || st?.dot_running)

  return (
    <section className="panel">
      {/* Header + View Tabs */}
      <div className="panel-header">
        <div className="panel-title-group">
          <div className="panel-icon-badge">
            <Lock size={18} />
          </div>
          <div>
            <h2>Encrypted DNS</h2>
            <p className="panel-subtitle">
              Serve DNS-over-HTTPS and DNS-over-TLS to phones, laptops, and browsers
            </p>
          </div>
        </div>

        <div className="enc-header-right">
          <div className="enc-live-pills">
            {pqc?.ready && (
              <span
                className="enc-live-pill on"
                title={`${pqc.standard}: ${(pqc.supported_groups || []).join(', ')}`}
              >
                <span className="status-dot" />
                {pqc.mode === 'strict' ? 'PQ Strict' : 'PQ Ready'}
              </span>
            )}
            <span className={`enc-live-pill ${st?.doh_running ? 'on' : ''}`}>
              <span className="status-dot" />
              DoH {st?.doh_running ? 'On' : 'Off'}
            </span>
            <span className={`enc-live-pill ${st?.dot_running ? 'on' : ''}`}>
              <span className="status-dot" />
              DoT {st?.dot_running ? 'On' : 'Off'}
            </span>
          </div>

          <div className="segmented-control" role="tablist" aria-label="Encrypted DNS views">
            <button
              type="button"
              role="tab"
              aria-selected={view === 'config'}
              className={`segment-btn ${view === 'config' ? 'active' : ''}`}
              onClick={() => setView('config')}
            >
              Configuration
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={view === 'connect'}
              className={`segment-btn ${view === 'connect' ? 'active' : ''}`}
              onClick={() => setView('connect')}
            >
              Connect Devices
            </button>
          </div>
        </div>
      </div>

      <div key={view} className="view-fade">
        {view === 'config' ? (
          <div className="enc-stack">
            <div className="enc-lan-note">
              <Info size={15} />
              <span>
                <strong>On a trusted home LAN?</strong> Standard DNS (port <code>53</code>) is
                already the fastest option with zero TLS overhead — BlockerD encrypts your upstream
                lookups via DoH automatically. Enable DoH or DoT for <strong>remote 5G / travel Wi-Fi</strong>,{' '}
                <strong>Android Private DNS / iOS profiles</strong>, or shared/office networks.
              </span>
            </div>

            {/* Step 1: Protocol Listeners */}
            <div className="enc-protocol-grid">
              {/* DoH Card */}
              <div className={`enc-proto-card ${cfg.doh_enabled ? 'active' : ''}`}>
                <div className="enc-proto-head">
                  <div>
                    <div className="enc-proto-title-row">
                      <strong>DNS-over-HTTPS (DoH)</strong>
                      {st?.doh_running && <span className="badge badge-allow">Listening</span>}
                    </div>
                    <span className="enc-proto-desc">
                      Best for iOS, macOS, and web browsers (<code>/dns-query</code>)
                    </span>
                  </div>
                  <button
                    type="button"
                    role="switch"
                    aria-checked={cfg.doh_enabled}
                    aria-label="Enable DNS-over-HTTPS"
                    disabled={readOnly}
                    className={`switch-toggle ${cfg.doh_enabled ? 'on' : ''}`}
                    onClick={() => setCfg({ ...cfg, doh_enabled: !cfg.doh_enabled })}
                  >
                    <span className="switch-thumb" />
                  </button>
                </div>

                {st?.doh_running && dohURL && (
                  <div className="enc-active-endpoint">
                    <code title={dohURL}>{dohURL}</code>
                    <button
                      type="button"
                      className={`btn-icon-table ghost copy-btn-anim ${copiedKey === 'doh-live' ? 'copied' : ''}`}
                      title={copiedKey === 'doh-live' ? 'Copied!' : 'Copy DoH URL'}
                      onClick={() => copyText('doh-live', dohURL, 'DoH URL')}
                    >
                      {copiedKey === 'doh-live' ? <Check size={13} /> : <Copy size={13} />}
                    </button>
                  </div>
                )}

                {st?.doh_error && (
                  <p className="error" style={{ margin: 0, fontSize: 12 }}>
                    {st.doh_error}
                  </p>
                )}

                {cfg.doh_enabled && (
                  <div className="enc-proto-body">
                    <div className="form-field">
                      <label>Listen Address</label>
                      <input
                        type="text"
                        className="form-input"
                        disabled={readOnly}
                        placeholder=":8443"
                        value={cfg.doh_addr}
                        onChange={(e) => setCfg({ ...cfg, doh_addr: e.target.value })}
                      />
                    </div>

                    <button
                      type="button"
                      className="enc-adv-toggle"
                      onClick={() => setShowDohAdv((v) => !v)}
                    >
                      <ChevronDown size={13} className={showDohAdv ? 'open' : ''} />
                      <span>Advanced (public port &amp; reverse proxy)</span>
                    </button>

                    {showDohAdv && (
                      <div className="enc-adv-fields">
                        <div className="form-field">
                          <label>External Public Port (optional)</label>
                          <input
                            type="number"
                            className="form-input"
                            disabled={readOnly}
                            min={0}
                            max={65535}
                            placeholder="Auto (e.g. 443)"
                            value={cfg.doh_port || ''}
                            onChange={(e) =>
                              setCfg({ ...cfg, doh_port: Math.max(0, Number(e.target.value) || 0) })
                            }
                          />
                        </div>
                        <label className="enc-check-row">
                          <input
                            type="checkbox"
                            disabled={readOnly}
                            checked={cfg.doh_trust_xff}
                            onChange={(e) => setCfg({ ...cfg, doh_trust_xff: e.target.checked })}
                          />
                          <span>Trust X-Forwarded-For (behind Caddy / Nginx)</span>
                        </label>
                      </div>
                    )}
                  </div>
                )}
              </div>

              {/* DoT Card */}
              <div className={`enc-proto-card ${cfg.dot_enabled ? 'active' : ''}`}>
                <div className="enc-proto-head">
                  <div>
                    <div className="enc-proto-title-row">
                      <strong>DNS-over-TLS (DoT)</strong>
                      {st?.dot_running && <span className="badge badge-allow">Listening</span>}
                    </div>
                    <span className="enc-proto-desc">
                      Required for Android Private DNS and routers (port <code>853</code>)
                    </span>
                  </div>
                  <button
                    type="button"
                    role="switch"
                    aria-checked={cfg.dot_enabled}
                    aria-label="Enable DNS-over-TLS"
                    disabled={readOnly}
                    className={`switch-toggle ${cfg.dot_enabled ? 'on' : ''}`}
                    onClick={() => setCfg({ ...cfg, dot_enabled: !cfg.dot_enabled })}
                  >
                    <span className="switch-thumb" />
                  </button>
                </div>

                {st?.dot_running && dotHost && (
                  <div className="enc-active-endpoint">
                    <code title={dotHost}>{dotHost}</code>
                    <button
                      type="button"
                      className={`btn-icon-table ghost copy-btn-anim ${copiedKey === 'dot-live' ? 'copied' : ''}`}
                      title={copiedKey === 'dot-live' ? 'Copied!' : 'Copy DoT hostname'}
                      onClick={() => copyText('dot-live', dotHost, 'DoT hostname')}
                    >
                      {copiedKey === 'dot-live' ? <Check size={13} /> : <Copy size={13} />}
                    </button>
                  </div>
                )}

                {st?.dot_error && (
                  <p className="error" style={{ margin: 0, fontSize: 12 }}>
                    {st.dot_error}
                  </p>
                )}

                {cfg.dot_enabled && (
                  <div className="enc-proto-body">
                    <div className="form-field">
                      <label>Listen Address</label>
                      <input
                        type="text"
                        className="form-input"
                        disabled={readOnly}
                        placeholder=":853"
                        value={cfg.dot_addr}
                        onChange={(e) => setCfg({ ...cfg, dot_addr: e.target.value })}
                      />
                    </div>

                    <button
                      type="button"
                      className="enc-adv-toggle"
                      onClick={() => setShowDotAdv((v) => !v)}
                    >
                      <ChevronDown size={13} className={showDotAdv ? 'open' : ''} />
                      <span>Advanced (public port)</span>
                    </button>

                    {showDotAdv && (
                      <div className="enc-adv-fields">
                        <div className="form-field">
                          <label>External Public Port (optional)</label>
                          <input
                            type="number"
                            className="form-input"
                            disabled={readOnly}
                            min={0}
                            max={65535}
                            placeholder="Auto (853)"
                            value={cfg.dot_port || ''}
                            onChange={(e) =>
                              setCfg({ ...cfg, dot_port: Math.max(0, Number(e.target.value) || 0) })
                            }
                          />
                        </div>
                      </div>
                    )}
                  </div>
                )}
              </div>
            </div>

            {/* Step 2: Hostname & TLS Certificate (flat, clean block) */}
            <div className="enc-block">
              <div className="enc-block-row">
                <div className="form-field">
                  <label>Server Hostname</label>
                  <input
                    type="text"
                    className="form-input"
                    disabled={readOnly}
                    placeholder="e.g. dns.yourdomain.com or raspi-400.local"
                    value={cfg.hostname}
                    onChange={(e) => setCfg({ ...cfg, hostname: e.target.value })}
                  />
                </div>

                <div className="form-field">
                  <label>TLS Certificate</label>
                  <Select
                    ariaLabel="TLS Certificate mode"
                    disabled={readOnly}
                    value={cfg.cert_mode}
                    onChange={(v) => setCfg({ ...cfg, cert_mode: v as EncryptedCertMode })}
                    options={[
                      { value: 'selfsigned', label: 'Self-Signed (LAN / Testing)' },
                      { value: 'files', label: 'Certificate Files on Disk (certbot / acme.sh)' },
                      { value: 'pem', label: 'Paste PEM Certificate & Key' },
                      { value: 'autocert', label: "Let's Encrypt Automatic (Port 443)" },
                    ]}
                  />
                </div>
              </div>

              {/* Compact Cert Status Line + Mode-Specific Inputs */}
              {cfg.cert_mode === 'selfsigned' && (
                <div className="enc-cert-inline">
                  <div className="enc-cert-inline-text">
                    {cert?.valid && cert.self_signed ? (
                      <>
                        <span className="badge badge-warning">Self-Signed Ready</span>
                        <span>
                          <code>{cert.subject}</code>
                          {cert.key_alg ? ` · ${cert.key_alg}` : ''} · {cert.days_left}d remaining
                          (SANs: {st?.server_ips?.join(', ') || 'auto'})
                        </span>
                      </>
                    ) : (
                      <span>
                        A 10-year ECDSA P-384 certificate for <code>{cfg.hostname || 'this host'}</code>{' '}
                        and <code>{st?.server_ips?.[0] || 'LAN IP'}</code> is created automatically
                        when you enable DoH or DoT.
                      </span>
                    )}
                  </div>
                  {!readOnly && (
                    <button
                      type="button"
                      className="btn btn-sm btn-ghost"
                      disabled={genCertMut.isPending}
                      onClick={() => genCertMut.mutate()}
                    >
                      <RefreshCw size={13} className={genCertMut.isPending ? 'spin' : ''} />
                      <span>{cert?.self_signed ? 'Regenerate' : 'Generate Now'}</span>
                    </button>
                  )}
                </div>
              )}

              {cfg.cert_mode === 'files' && (
                <div className="enc-block-row" style={{ marginTop: 12 }}>
                  <div className="form-field">
                    <label>Certificate Chain Path</label>
                    <input
                      type="text"
                      className="form-input"
                      disabled={readOnly}
                      placeholder="/etc/letsencrypt/live/dns.example.com/fullchain.pem"
                      value={cfg.cert_file}
                      onChange={(e) => setCfg({ ...cfg, cert_file: e.target.value })}
                    />
                  </div>
                  <div className="form-field">
                    <label>Private Key Path</label>
                    <input
                      type="text"
                      className="form-input"
                      disabled={readOnly}
                      placeholder="/etc/letsencrypt/live/dns.example.com/privkey.pem"
                      value={cfg.key_file}
                      onChange={(e) => setCfg({ ...cfg, key_file: e.target.value })}
                    />
                  </div>
                </div>
              )}

              {cfg.cert_mode === 'pem' && (
                <div className="enc-block-row" style={{ marginTop: 12 }}>
                  <div className="form-field">
                    <label>Certificate Chain (PEM)</label>
                    <textarea
                      className="form-input enc-pem-area"
                      rows={4}
                      disabled={readOnly}
                      placeholder="-----BEGIN CERTIFICATE-----"
                      value={cfg.cert_pem ?? ''}
                      onChange={(e) => setCfg({ ...cfg, cert_pem: e.target.value })}
                    />
                  </div>
                  <div className="form-field">
                    <label>
                      Private Key (PEM){' '}
                      {st?.has_key_pem && <span className="badge badge-allow">Saved</span>}
                    </label>
                    <textarea
                      className="form-input enc-pem-area"
                      rows={4}
                      disabled={readOnly}
                      placeholder={
                        st?.has_key_pem
                          ? 'Leave blank to keep saved private key'
                          : '-----BEGIN PRIVATE KEY-----'
                      }
                      value={cfg.key_pem ?? ''}
                      onChange={(e) => setCfg({ ...cfg, key_pem: e.target.value })}
                    />
                  </div>
                </div>
              )}

              {cfg.cert_mode === 'autocert' && (
                <div className="form-field" style={{ marginTop: 12 }}>
                  <label>Public Domain (requires external port 443)</label>
                  <input
                    type="text"
                    className="form-input"
                    disabled={readOnly}
                    placeholder="dns.yourdomain.com"
                    value={cfg.autocert_domain}
                    onChange={(e) => setCfg({ ...cfg, autocert_domain: e.target.value })}
                  />
                </div>
              )}

              {cert?.valid && !cert.self_signed && cfg.cert_mode !== 'selfsigned' && (
                <div className="enc-cert-inline" style={{ marginTop: 12 }}>
                  <div className="enc-cert-inline-text">
                    <CheckCircle2 size={14} style={{ color: 'var(--allow)' }} />
                    <span>
                      <strong>Trusted CA:</strong> {cert.issuer} · <code>{cert.subject}</code>
                      {cert.key_alg ? ` · ${cert.key_alg}` : ''}
                      {typeof cert.days_left === 'number' && cert.days_left > 0
                        ? ` · ${cert.days_left}d left`
                        : ''}
                    </span>
                  </div>
                </div>
              )}

              {/* Post-Quantum TLS Key Exchange (NIST FIPS 203 ML-KEM) */}
              <div className="enc-pqc-row">
                <div className="enc-pqc-info">
                  <div className="enc-pqc-title">
                    <ShieldCheck size={15} />
                    <strong>Post-Quantum TLS</strong>
                    <span className="badge badge-allow">
                      {pqc?.standard || 'NIST FIPS 203 (ML-KEM)'}
                    </span>
                  </div>
                  <div className="enc-pqc-meta">
                    <span>
                      Groups:{' '}
                      <code>
                        {(pqc?.supported_groups || ['X25519MLKEM768', 'SecP256r1MLKEM768', 'SecP384r1MLKEM1024']).join(
                          ', '
                        )}
                      </code>
                    </span>
                    {pqc?.outbound?.last_curve && (
                      <span>
                        Upstream DoH: <code>{pqc.outbound.last_curve}</code>
                        {pqc.outbound.last_tls_version ? ` (${pqc.outbound.last_tls_version})` : ''}
                      </span>
                    )}
                    {pqc?.inbound?.last_curve && (
                      <span>
                        Inbound: <code>{pqc.inbound.last_curve}</code> ({pqc.inbound.pq_handshakes} PQ /{' '}
                        {pqc.inbound.classical_handshakes} classical)
                      </span>
                    )}
                  </div>
                </div>

                <div className="form-field enc-pqc-select">
                  <label>Key Exchange Mode</label>
                  <Select
                    ariaLabel="Key Exchange Mode"
                    disabled={readOnly}
                    value={cfg.pq_mode || 'hybrid'}
                    onChange={(v) => setCfg({ ...cfg, pq_mode: v as PQMode })}
                    options={[
                      { value: 'hybrid', label: 'Hybrid PQ + Fallback (Recommended)' },
                      { value: 'strict', label: 'Strict PQ-Only (TLS 1.3 ML-KEM)' },
                    ]}
                  />
                </div>
              </div>
            </div>

            {/* Footer Action Row */}
            <div className="enc-footer-bar">
              {anyRunning ? (
                <button
                  type="button"
                  className="btn btn-ghost btn-sm"
                  onClick={() => setView('connect')}
                >
                  <Smartphone size={14} />
                  <span>Setup iPhone, Mac, Android &amp; Browsers →</span>
                </button>
              ) : (
                <span className="hint" style={{ fontSize: 12.5 }}>
                  Changes apply immediately without restarting BlockerD.
                </span>
              )}

              {!readOnly && (
                <button
                  type="button"
                  className="btn btn-primary"
                  disabled={saveMut.isPending}
                  onClick={() => saveMut.mutate()}
                >
                  <Save size={14} />
                  <span>{saveMut.isPending ? 'Applying…' : 'Save & Apply Live'}</span>
                </button>
              )}
            </div>
          </div>
        ) : (
          /* Tab 2: Connect Devices */
          <div className="enc-stack">
            {!anyRunning && (
              <div className="enc-banner-warn">
                <AlertTriangle size={15} />
                <span>
                  Both DoH and DoT are currently off. Enable at least one listener first so your
                  devices can connect.
                </span>
                <button
                  type="button"
                  className="btn btn-sm btn-secondary"
                  style={{ marginLeft: 'auto' }}
                  onClick={() => setView('config')}
                >
                  Open Configuration
                </button>
              </div>
            )}

            <div className="enc-platform-tabs" role="tablist" aria-label="Device platform">
              <button
                type="button"
                role="tab"
                aria-selected={platform === 'apple'}
                className={`client-filter-pill ${platform === 'apple' ? 'active' : ''}`}
                onClick={() => setPlatform('apple')}
              >
                <Smartphone size={13} />
                <span>Apple (iOS &amp; macOS)</span>
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={platform === 'android'}
                className={`client-filter-pill ${platform === 'android' ? 'active' : ''}`}
                onClick={() => setPlatform('android')}
              >
                <Lock size={13} />
                <span>Android Private DNS</span>
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={platform === 'browsers'}
                className={`client-filter-pill ${platform === 'browsers' ? 'active' : ''}`}
                onClick={() => setPlatform('browsers')}
              >
                <Globe size={13} />
                <span>Web Browsers</span>
              </button>
            </div>

            {platform === 'apple' && (
              <div className="enc-block">
                <p className="hint" style={{ margin: '0 0 14px', fontSize: 13 }}>
                  Download a native <code>.mobileconfig</code> profile for iOS 14+, iPadOS 14+, or
                  macOS 11+. Open the file on your device and approve it in{' '}
                  <strong>Settings → General → VPN &amp; Device Management</strong>.
                </p>

                <div className="enc-block-row">
                  <div className="form-field">
                    <label>Protocol</label>
                    <Select
                      ariaLabel="Profile protocol"
                      value={mcProto}
                      onChange={(v) => setMcProto(v as 'doh' | 'dot')}
                      options={[
                        { value: 'doh', label: 'DNS-over-HTTPS (DoH)' },
                        { value: 'dot', label: 'DNS-over-TLS (DoT)' },
                      ]}
                    />
                  </div>
                  <div className="form-field">
                    <label>Profile Name</label>
                    <input
                      type="text"
                      className="form-input"
                      value={mcName}
                      onChange={(e) => setMcName(e.target.value)}
                    />
                  </div>
                  <div className="form-field">
                    <label>Limit to Home Wi-Fi SSID(s) (optional)</label>
                    <input
                      type="text"
                      className="form-input"
                      placeholder="Leave blank for all networks"
                      value={mcSSIDs}
                      onChange={(e) => setMcSSIDs(e.target.value)}
                    />
                  </div>
                  <div className="form-field">
                    <label>Bootstrap Server IP (optional)</label>
                    <input
                      type="text"
                      className="form-input"
                      placeholder={st?.server_ips?.[0] || 'e.g. 10.0.2.140'}
                      value={mcServerIPs}
                      onChange={(e) => setMcServerIPs(e.target.value)}
                    />
                  </div>
                </div>

                {cert?.self_signed && (
                  <label className="enc-check-row" style={{ marginTop: 12 }}>
                    <input
                      type="checkbox"
                      checked={mcIncludeCert}
                      onChange={(e) => setMcIncludeCert(e.target.checked)}
                    />
                    <span>
                      Embed self-signed certificate (enable trust under{' '}
                      <strong>Settings → General → About → Certificate Trust Settings</strong>)
                    </span>
                  </label>
                )}

                <div style={{ marginTop: 16 }}>
                  <button
                    type="button"
                    className="btn btn-primary"
                    disabled={downloadProfileMut.isPending}
                    onClick={() => downloadProfileMut.mutate()}
                  >
                    <Download size={14} />
                    <span>
                      {downloadProfileMut.isPending
                        ? 'Generating…'
                        : `Download ${mcProto.toUpperCase()} .mobileconfig`}
                    </span>
                  </button>
                </div>
              </div>
            )}

            {platform === 'android' && (
              <div className="enc-block">
                <p className="hint" style={{ margin: '0 0 12px', fontSize: 13 }}>
                  On Android 9+, open{' '}
                  <strong>Settings → Network &amp; internet → Private DNS</strong>, select{' '}
                  <strong>Private DNS provider hostname</strong>, and paste:
                </p>
                <div className="enc-copy-line">
                  <code>{dotHost || 'dns.yourdomain.com'}</code>
                  <button
                    type="button"
                    className={`btn btn-sm btn-secondary copy-btn-anim ${copiedKey === 'android-dot' ? 'copied' : ''}`}
                    disabled={!dotHost}
                    onClick={() => copyText('android-dot', dotHost, 'Private DNS hostname')}
                  >
                    {copiedKey === 'android-dot' ? <Check size={13} /> : <Copy size={13} />}
                    <span>{copiedKey === 'android-dot' ? 'Copied' : 'Copy'}</span>
                  </button>
                </div>
                <p className="hint" style={{ margin: '10px 0 0', fontSize: 12 }}>
                  Requires DoT listening on port <code>853</code> with a CA-signed certificate (such
                  as Let&apos;s Encrypt).
                </p>
              </div>
            )}

            {platform === 'browsers' && (
              <div className="enc-block">
                <p className="hint" style={{ margin: '0 0 12px', fontSize: 13 }}>
                  In Chrome, Edge, Firefox, or Brave, open{' '}
                  <strong>Settings → Privacy &amp; Security → Use Secure DNS → Custom</strong> and
                  paste:
                </p>
                <div className="enc-copy-line">
                  <code>{dohURL || 'https://dns.yourdomain.com/dns-query'}</code>
                  <button
                    type="button"
                    className={`btn btn-sm btn-secondary copy-btn-anim ${copiedKey === 'browser-doh' ? 'copied' : ''}`}
                    disabled={!dohURL}
                    onClick={() => copyText('browser-doh', dohURL, 'DoH URL')}
                  >
                    {copiedKey === 'browser-doh' ? <Check size={13} /> : <Copy size={13} />}
                    <span>{copiedKey === 'browser-doh' ? 'Copied' : 'Copy'}</span>
                  </button>
                </div>
              </div>
            )}
          </div>
        )}
      </div>
    </section>
  )
}
