import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import Select from '../components/Select'
import {
  Bell,
  CheckCircle2,
  Pencil,
  Plus,
  Send,
  Trash2,
  XCircle,
} from 'lucide-react'
import { AlertEventType, AlertProvider, AlertWebhook, api } from '../api'
import Modal from '../components/Modal'
import { GhostCardList } from '../components/Ghost'
import { useToast } from '../components/Toast'
import { useConfirm } from '../components/ConfirmDialog'

const PROVIDERS: { id: AlertProvider; label: string; placeholder: string; tokenHint: string }[] = [
  {
    id: 'slack',
    label: 'Slack',
    placeholder: 'https://hooks.slack.com/services/T000/B000/XXXX',
    tokenHint: 'Optional (Slack incoming webhooks embed auth in the URL)',
  },
  {
    id: 'discord',
    label: 'Discord',
    placeholder: 'https://discord.com/api/webhooks/123456/abcdef',
    tokenHint: 'Optional (Discord webhooks embed auth in the URL)',
  },
  {
    id: 'ntfy',
    label: 'ntfy',
    placeholder: 'https://ntfy.sh/my-blockerd-alerts',
    tokenHint: 'Optional access token (sent as Authorization: Bearer)',
  },
  {
    id: 'gotify',
    label: 'Gotify',
    placeholder: 'https://gotify.home.lan/message',
    tokenHint: 'Application token (sent as X-Gotify-Key header)',
  },
  {
    id: 'generic',
    label: 'Generic JSON',
    placeholder: 'https://hooks.example.com/blockerd',
    tokenHint: 'Optional Bearer token (Authorization: Bearer)',
  },
]

const EVENTS: { id: AlertEventType; label: string; desc: string }[] = [
  { id: 'blocklist_error', label: 'Blocklist sync failed', desc: 'When a subscribed blocklist fails to download' },
  { id: 'upstream_down', label: 'Upstream DNS down', desc: 'When all upstream resolvers fail (SERVFAIL)' },
  { id: 'threat_alert', label: 'Threat Intel alert', desc: 'When a high-risk phishing/DGA/tunneling threat fires (Pro)' },
  { id: 'new_client', label: 'New device detected', desc: 'When a previously unseen LAN device queries DNS' },
]

const EVENT_LABELS: Record<string, string> = {
  blocklist_error: 'Blocklist Error',
  upstream_down: 'Upstream Down',
  threat_alert: 'Threat Alert',
  new_client: 'New Device',
  test: 'Test',
}

const PROVIDER_LABELS: Record<string, string> = {
  slack: 'Slack',
  discord: 'Discord',
  ntfy: 'ntfy',
  gotify: 'Gotify',
  generic: 'Generic JSON',
}

type Draft = {
  id: string | null
  name: string
  provider: AlertProvider
  url: string
  token: string
  hasToken: boolean
  clearToken: boolean
  enabled: boolean
  events: AlertEventType[]
}

const NEW_DRAFT: Draft = {
  id: null,
  name: '',
  provider: 'slack',
  url: '',
  token: '',
  hasToken: false,
  clearToken: false,
  enabled: true,
  events: ['blocklist_error', 'upstream_down', 'threat_alert'],
}

export default function Alerts({ readOnly = false }: { readOnly?: boolean }) {
  const qc = useQueryClient()
  const toast = useToast()
  const confirmDialog = useConfirm()

  const alertsQ = useQuery({
    queryKey: ['alerts'],
    queryFn: api.alerts,
    refetchInterval: 15000,
  })

  const [tab, setTab] = useState<'webhooks' | 'history'>('webhooks')
  const [modalOpen, setModalOpen] = useState(false)
  const [draft, setDraft] = useState<Draft>(NEW_DRAFT)
  const [testingId, setTestingId] = useState<string | null>(null)

  const invalidate = () => qc.invalidateQueries({ queryKey: ['alerts'] })

  const saveMut = useMutation({
    mutationFn: () => {
      const payload = {
        name: draft.name.trim(),
        provider: draft.provider,
        url: draft.url.trim(),
        token: draft.token.trim() || undefined,
        enabled: draft.enabled,
        events: draft.events,
      }
      if (draft.id) {
        return api.updateAlert(draft.id, { ...payload, clear_token: draft.clearToken })
      }
      return api.createAlert(payload)
    },
    onSuccess: () => {
      toast.success(draft.id ? 'Webhook updated' : 'Webhook added')
      setModalOpen(false)
      invalidate()
    },
    onError: (e: Error) => toast.error(e.message || 'Failed to save webhook'),
  })

  const toggleMut = useMutation({
    mutationFn: (w: AlertWebhook) =>
      api.updateAlert(w.id, {
        name: w.name,
        provider: w.provider,
        url: w.url,
        enabled: !w.enabled,
        events: w.events,
      }),
    onSuccess: () => invalidate(),
    onError: (e: Error) => toast.error(e.message || 'Failed to update webhook'),
  })

  const deleteMut = useMutation({
    mutationFn: (id: string) => api.deleteAlert(id),
    onSuccess: () => {
      toast.info('Webhook deleted')
      invalidate()
    },
    onError: (e: Error) => toast.error(e.message || 'Failed to delete webhook'),
  })

  const testMut = useMutation({
    mutationFn: (id: string) => {
      setTestingId(id)
      return api.testAlert(id)
    },
    onSuccess: (del) => {
      invalidate()
      if (del.ok) {
        toast.success(`Test sent to ${del.webhook_name} (HTTP ${del.status_code} · ${del.latency_ms}ms)`)
      } else {
        toast.error(`Test failed: ${del.error || 'delivery error'}`)
      }
    },
    onError: (e: Error) => toast.error(e.message || 'Test delivery failed'),
    onSettled: () => setTestingId(null),
  })

  const openCreate = () => {
    setDraft(NEW_DRAFT)
    setModalOpen(true)
  }

  const openEdit = (w: AlertWebhook) => {
    setDraft({
      id: w.id,
      name: w.name,
      provider: w.provider,
      url: w.url,
      token: '',
      hasToken: !!w.has_token,
      clearToken: false,
      enabled: w.enabled,
      events: w.events,
    })
    setModalOpen(true)
  }

  const toggleEvent = (ev: AlertEventType) => {
    setDraft((d) => ({
      ...d,
      events: d.events.includes(ev) ? d.events.filter((x) => x !== ev) : [...d.events, ev],
    }))
  }

  const webhooks = alertsQ.data?.webhooks ?? []
  const deliveries = alertsQ.data?.deliveries ?? []
  const providerMeta = PROVIDERS.find((p) => p.id === draft.provider) ?? PROVIDERS[0]

  return (
    <section className="panel">
      <div className="panel-header">
        <div className="panel-title-group">
          <div className="panel-icon-badge">
            <Bell size={18} />
          </div>
          <div>
            <h2>Alert Webhooks</h2>
            <p className="panel-subtitle">
              Send instant notifications to Slack, Discord, ntfy, Gotify, or custom webhooks
            </p>
          </div>
        </div>

        <div className="enc-header-right">
          <div className="segmented-control" role="tablist" aria-label="Alerts view">
            <button
              type="button"
              role="tab"
              aria-selected={tab === 'webhooks'}
              className={`segment-btn ${tab === 'webhooks' ? 'active' : ''}`}
              onClick={() => setTab('webhooks')}
            >
              Webhooks ({webhooks.length})
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={tab === 'history'}
              className={`segment-btn ${tab === 'history' ? 'active' : ''}`}
              onClick={() => setTab('history')}
            >
              Delivery Log ({deliveries.length})
            </button>
          </div>
          {!readOnly && (
            <button type="button" className="btn btn-primary" onClick={openCreate}>
              <Plus size={14} />
              <span>Add Webhook</span>
            </button>
          )}
        </div>
      </div>

      <div key={tab} className="view-fade">
        {tab === 'webhooks' ? (
          alertsQ.isPending && !alertsQ.data ? (
            <GhostCardList count={2} />
          ) : webhooks.length === 0 ? (
            <div className="alert-empty-box">
              <Bell size={24} style={{ opacity: 0.45 }} />
              <strong>No alert webhooks configured yet</strong>
              <p className="hint" style={{ margin: 0 }}>
                Get notified on Slack, Discord, ntfy, or Gotify when a blocklist fails to refresh,
                an upstream DNS resolver goes down, a new device joins, or a high-risk threat fires.
              </p>
              {!readOnly && (
                <button type="button" className="btn btn-primary btn-sm" onClick={openCreate}>
                  <Plus size={14} />
                  <span>Add Your First Webhook</span>
                </button>
              )}
            </div>
          ) : (
            <div className="alert-list">
              {webhooks.map((w) => (
                <div key={w.id} className={`alert-card ${w.enabled ? '' : 'disabled'}`}>
                  <div className="alert-card-top">
                    <div className="alert-card-info">
                      <div className="alert-card-title-row">
                        <strong>{w.name}</strong>
                        <span className="badge badge-neutral">
                          {PROVIDER_LABELS[w.provider] || w.provider}
                        </span>
                        {w.last_error ? (
                          <span className="badge badge-block" title={w.last_error}>
                            Last delivery failed
                          </span>
                        ) : w.last_sent_at ? (
                          <span className="badge badge-allow">
                            Delivered {new Date(w.last_sent_at * 1000).toLocaleTimeString()}
                          </span>
                        ) : null}
                      </div>
                      <code className="alert-url">{w.url}</code>
                    </div>

                    <div className="alert-card-actions">
                      {!readOnly && (
                        <>
                          <button
                            type="button"
                            className="btn btn-sm btn-secondary"
                            disabled={testingId === w.id}
                            onClick={() => testMut.mutate(w.id)}
                          >
                            <Send size={12} />
                            <span>{testingId === w.id ? 'Sending…' : 'Test'}</span>
                          </button>
                          <button
                            type="button"
                            className="btn-icon-table ghost"
                            title="Edit webhook"
                            onClick={() => openEdit(w)}
                          >
                            <Pencil size={14} />
                          </button>
                          <button
                            type="button"
                            className="btn-icon-table ghost"
                            title="Delete webhook"
                            onClick={async () => {
                              const ok = await confirmDialog({
                                title: `Delete Webhook "${w.name}"?`,
                                message: `Notifications will no longer be delivered to "${w.name}".`,
                                confirmLabel: 'Delete Webhook',
                                tone: 'danger',
                              })
                              if (ok) deleteMut.mutate(w.id)
                            }}
                          >
                            <Trash2 size={14} />
                          </button>
                          <button
                            type="button"
                            role="switch"
                            aria-checked={w.enabled}
                            aria-label={`Toggle ${w.name}`}
                            className={`switch-toggle ${w.enabled ? 'on' : ''}`}
                            onClick={() => toggleMut.mutate(w)}
                          >
                            <span className="switch-thumb" />
                          </button>
                        </>
                      )}
                    </div>
                  </div>

                  <div className="alert-event-pills">
                    {w.events.map((ev) => (
                      <span key={ev} className="alert-event-pill">
                        {EVENT_LABELS[ev] || ev}
                      </span>
                    ))}
                  </div>
                  {w.last_error && (
                    <div className="error" style={{ fontSize: 12, marginTop: 6 }}>
                      {w.last_error}
                    </div>
                  )}
                </div>
              ))}
            </div>
          )
        ) : deliveries.length === 0 ? (
          <p className="empty">No alerts have been delivered since the server started.</p>
        ) : (
          <div className="table-responsive">
            <table className="modern-table fixed-table">
              <thead>
                <tr>
                  <th className="col-fluid">Webhook</th>
                  <th className="col-event">Event</th>
                  <th className="col-status">Status</th>
                  <th className="col-num text-right">Latency</th>
                  <th className="col-time text-right">Time</th>
                </tr>
              </thead>
              <tbody>
                {deliveries.map((d, i) => (
                  <tr key={`${d.time}-${d.webhook_id}-${i}`}>
                    <td className="col-fluid" title={`${d.webhook_name} (${PROVIDER_LABELS[d.provider] || d.provider})`}>
                      <strong>{d.webhook_name}</strong>{' '}
                      <span className="hint" style={{ fontSize: 11.5 }}>
                        ({PROVIDER_LABELS[d.provider] || d.provider})
                      </span>
                    </td>
                    <td className="col-event">
                      <span className="alert-event-pill">{EVENT_LABELS[d.event] || d.event}</span>
                    </td>
                    <td className="col-status">
                      {d.ok ? (
                        <span className="badge badge-allow" style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                          <CheckCircle2 size={12} />
                          HTTP {d.status_code}
                        </span>
                      ) : (
                        <span className="badge badge-block" title={d.error} style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                          <XCircle size={12} />
                          {d.error || 'Failed'}
                        </span>
                      )}
                    </td>
                    <td className="col-num text-right cell-time">{d.latency_ms} ms</td>
                    <td className="col-time text-right cell-time">{new Date(d.time * 1000).toLocaleTimeString()}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {/* Add / Edit Webhook Modal */}
      <Modal
        isOpen={modalOpen}
        onClose={() => setModalOpen(false)}
        title={draft.id ? 'Edit Alert Webhook' : 'Add Alert Webhook'}
        maxWidth="560px"
      >
        <div className="alert-modal-form">
          <div className="enc-block-row">
            <div className="form-field">
              <label>Name</label>
              <input
                className="form-input"
                placeholder="e.g. Homelab Discord"
                value={draft.name}
                onChange={(e) => setDraft({ ...draft, name: e.target.value })}
              />
            </div>
            <div className="form-field">
              <label>Provider</label>
              <Select
                ariaLabel="Alert provider"
                value={draft.provider}
                onChange={(v) => setDraft({ ...draft, provider: v as AlertProvider })}
                options={PROVIDERS.map((p) => ({ value: p.id, label: p.label }))}
              />
            </div>
          </div>

          <div className="form-field">
            <label>Webhook URL</label>
            <input
              className="form-input"
              placeholder={providerMeta.placeholder}
              value={draft.url}
              onChange={(e) => setDraft({ ...draft, url: e.target.value })}
            />
          </div>

          <div className="form-field">
            <label>
              Auth Token / Key (optional){' '}
              {draft.hasToken && !draft.clearToken && <span className="badge badge-allow">Saved</span>}
            </label>
            <input
              type="password"
              className="form-input"
              placeholder={
                draft.hasToken && !draft.clearToken
                  ? 'Leave blank to keep saved token'
                  : providerMeta.tokenHint
              }
              value={draft.token}
              onChange={(e) => setDraft({ ...draft, token: e.target.value, clearToken: false })}
            />
          </div>

          <div className="form-field">
            <label>Notify On Events (5-min dedup cooldown per event)</label>
            <div className="alert-events-grid">
              {EVENTS.map((ev) => (
                <label key={ev.id} className="alert-event-check">
                  <input
                    type="checkbox"
                    checked={draft.events.includes(ev.id)}
                    onChange={() => toggleEvent(ev.id)}
                  />
                  <span>
                    <strong>{ev.label}</strong>
                    <small>{ev.desc}</small>
                  </span>
                </label>
              ))}
            </div>
          </div>

          <div className="modal-actions" style={{ marginTop: 8 }}>
            <button type="button" className="btn btn-secondary" onClick={() => setModalOpen(false)}>
              Cancel
            </button>
            <button
              type="button"
              className="btn btn-primary"
              disabled={!draft.name.trim() || !draft.url.trim() || draft.events.length === 0 || saveMut.isPending}
              onClick={() => saveMut.mutate()}
            >
              <span>{saveMut.isPending ? 'Saving…' : draft.id ? 'Save Changes' : 'Create Webhook'}</span>
            </button>
          </div>
        </div>
      </Modal>
    </section>
  )
}
