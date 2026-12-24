import { useMutation, useQueryClient } from '@tanstack/react-query'
import { api, DebugDomainResult, DebugStep } from '../api'
import { useToast } from './Toast'
import {
  ShieldBan,
  ShieldCheck,
  Globe,
  PauseCircle,
  CheckCircle2,
  XCircle,
  MinusCircle,
  Zap,
  RotateCcw,
  Ban,
  CheckCircle,
  ArrowUpRight,
  AlertTriangle,
} from 'lucide-react'

interface DomainDebuggerViewProps {
  result: DebugDomainResult
  readOnly?: boolean
  admin?: boolean
  onRefresh: () => void
}

function stepBadge(step: DebugStep): { label: string; cls: string } {
  if (step.overridden) {
    return { label: 'Overridden', cls: 'dbg-badge-overridden' }
  }
  switch (step.status) {
    case 'block':
      return { label: 'Blocked', cls: 'dbg-badge-block' }
    case 'allow':
      return { label: 'Allowed', cls: 'dbg-badge-allow' }
    case 'local':
      return { label: 'Local DNS', cls: 'dbg-badge-local' }
    case 'paused':
      return { label: 'Paused', cls: 'dbg-badge-warn' }
    case 'hit':
      return { label: 'Cached', cls: 'dbg-badge-local' }
    case 'miss':
      return { label: 'Cache Miss', cls: 'dbg-badge-neutral' }
    default:
      return { label: 'No match', cls: 'dbg-badge-neutral' }
  }
}

function StepIcon({ step }: { step: DebugStep }) {
  if (step.overridden) {
    return <AlertTriangle size={15} className="dbg-step-icon overridden" />
  }
  switch (step.status) {
    case 'block':
      return <XCircle size={15} className="dbg-step-icon block" />
    case 'allow':
      return <CheckCircle2 size={15} className="dbg-step-icon allow" />
    case 'local':
      return <Globe size={15} className="dbg-step-icon local" />
    case 'paused':
      return <PauseCircle size={15} className="dbg-step-icon warn" />
    case 'hit':
      return <Zap size={15} className="dbg-step-icon local" />
    default:
      return <MinusCircle size={15} className="dbg-step-icon neutral" />
  }
}

export default function DomainDebuggerView({
  result,
  readOnly = false,
  admin = true,
  onRefresh,
}: DomainDebuggerViewProps) {
  const qc = useQueryClient()
  const toast = useToast()

  const addRule = useMutation({
    mutationFn: (kind: 'allow' | 'deny') => {
      if (admin && result.client_id) {
        return api.addRule({
          domain: result.domain,
          kind,
          scope: 'clients',
          clients: [result.client_id],
        })
      }
      return api.addRule({
        domain: result.domain,
        kind,
        scope: admin ? 'all' : 'self',
      })
    },
    onSuccess: (_, kind) => {
      const target = result.client_name ? ` for ${result.client_name}` : ''
      toast.success(
        `${kind === 'allow' ? 'Allow' : 'Deny'} rule added for ${result.domain}${target}`,
      )
      qc.invalidateQueries({ queryKey: ['rules'] })
      qc.invalidateQueries({ queryKey: ['summary'] })
      onRefresh()
    },
    onError: (err: Error) => toast.error(err.message || 'Failed to add rule'),
  })

  const purgeCache = useMutation({
    mutationFn: () => api.clearHost(result.domain),
    onSuccess: (r) => {
      toast.success(
        `Purged ${r.removed} cached ${r.removed === 1 ? 'record' : 'records'} for ${result.domain}`,
      )
      qc.invalidateQueries({ queryKey: ['cache'] })
      onRefresh()
    },
    onError: (err: Error) => toast.error(err.message || 'Failed to purge cache'),
  })

  const verdictMeta =
    result.verdict === 'blocked'
      ? { label: 'Blocked', cls: 'blocked', Icon: ShieldBan }
      : result.verdict === 'local'
        ? { label: 'Local DNS', cls: 'local', Icon: Globe }
        : result.verdict === 'paused'
          ? { label: 'Protection Paused', cls: 'paused', Icon: PauseCircle }
          : { label: 'Allowed', cls: 'allowed', Icon: ShieldCheck }

  const VerdictIcon = verdictMeta.Icon
  const hasCacheHit = result.steps.some((s) => s.stage === 'cache' && s.status === 'hit')

  return (
    <div className="dbg-results">
      {/* Verdict Banner */}
      <div className={`dbg-verdict-card ${verdictMeta.cls}`}>
        <div className="dbg-verdict-main">
          <div className={`dbg-verdict-icon ${verdictMeta.cls}`}>
            <VerdictIcon size={20} />
          </div>
          <div className="dbg-verdict-text">
            <div className="dbg-verdict-top">
              <span className={`dbg-verdict-pill ${verdictMeta.cls}`}>{verdictMeta.label}</span>
              <code className="dbg-verdict-domain">{result.domain}</code>
              <span className="qtype-badge">{result.qtype}</span>
              {result.client_name && (
                <span className="client-pill">Client: {result.client_name}</span>
              )}
            </div>
            <p className="dbg-verdict-summary">{result.summary}</p>
          </div>
        </div>

        {!readOnly && (
          <div className="dbg-verdict-actions">
            {result.verdict === 'blocked' ? (
              <button
                type="button"
                className="btn btn-sm btn-primary"
                disabled={addRule.isPending}
                onClick={() => addRule.mutate('allow')}
              >
                <CheckCircle size={13} />
                <span>
                  Allow{result.client_name ? ` for ${result.client_name}` : ''}
                </span>
              </button>
            ) : (
              <button
                type="button"
                className="btn btn-sm btn-danger-outline"
                disabled={addRule.isPending}
                onClick={() => addRule.mutate('deny')}
              >
                <Ban size={13} />
                <span>
                  Block{result.client_name ? ` for ${result.client_name}` : ''}
                </span>
              </button>
            )}
            {admin && hasCacheHit && (
              <button
                type="button"
                className="btn btn-sm btn-secondary"
                disabled={purgeCache.isPending}
                onClick={() => purgeCache.mutate()}
              >
                <RotateCcw size={13} />
                <span>Purge cache</span>
              </button>
            )}
          </div>
        )}
      </div>

      {/* Optional Live Upstream Probe */}
      {result.resolution && (
        <div className="dbg-probe-card">
          <div className="dbg-probe-header">
            <span className="dbg-probe-title">
              <ArrowUpRight size={14} />
              <span>Live Upstream DNS Probe</span>
            </span>
            <div className="dbg-probe-meta">
              <span className="qtype-badge">{result.resolution.rcode || 'UNKNOWN'}</span>
              {result.resolution.upstream && (
                <code className="dbg-probe-up">{result.resolution.upstream}</code>
              )}
              <span className="dbg-probe-ms">{result.resolution.ms.toFixed(1)} ms</span>
            </div>
          </div>
          {result.resolution.error ? (
            <p className="dbg-probe-err">{result.resolution.error}</p>
          ) : result.resolution.answers && result.resolution.answers.length > 0 ? (
            <div className="dbg-answer-chips">
              {result.resolution.answers.map((ans) => (
                <code key={ans} className="dbg-answer-chip">
                  {ans}
                </code>
              ))}
            </div>
          ) : (
            <p className="dbg-probe-muted">No answer records returned.</p>
          )}
        </div>
      )}

      {/* Evaluation Pipeline */}
      <div className="dbg-pipeline">
        <div className="dbg-pipeline-header">
          <span className="dbg-pipeline-title">Evaluation Trace (Priority Order)</span>
          {result.suffixes_checked && result.suffixes_checked.length > 1 && (
            <span className="dbg-suffixes">
              Suffixes checked:{' '}
              {result.suffixes_checked.map((s) => (
                <code key={s}>{s}</code>
              ))}
            </span>
          )}
        </div>

        <ol className="dbg-steps">
          {result.steps.map((step, idx) => {
            const badge = stepBadge(step)
            const active =
              step.status === 'block' ||
              step.status === 'allow' ||
              step.status === 'local' ||
              step.status === 'paused' ||
              step.status === 'hit'
            return (
              <li
                key={step.stage}
                className={`dbg-step ${active ? 'active' : ''} ${step.overridden ? 'overridden' : ''}`}
              >
                <div className="dbg-step-index">{idx + 1}</div>
                <div className="dbg-step-body">
                  <div className="dbg-step-head">
                    <div className="dbg-step-title-row">
                      <StepIcon step={step} />
                      <span className="dbg-step-label">{step.label}</span>
                    </div>
                    <span className={`dbg-badge ${badge.cls}`}>{badge.label}</span>
                  </div>
                  <p className="dbg-step-detail">{step.detail}</p>

                  {/* Custom Rule matches */}
                  {step.rule_matches && step.rule_matches.length > 0 && (
                    <div className="dbg-match-list">
                      {step.rule_matches.map((m) => (
                        <div key={m.id} className="dbg-match-item">
                          <span className="qtype-badge">{m.type}</span>
                          <code>{m.pattern}</code>
                          <span className="dbg-match-meta">{m.scope}</span>
                          {m.matched_on && m.matched_on !== result.domain && (
                            <span className="dbg-match-meta">
                              matched on <code>{m.matched_on}</code>
                            </span>
                          )}
                        </div>
                      ))}
                    </div>
                  )}

                  {/* Category matches */}
                  {step.category_matches && step.category_matches.length > 0 && (
                    <div className="dbg-match-list">
                      {step.category_matches.map((cm, i) => (
                        <div key={`${cm.category_id}-${i}`} className="dbg-match-item">
                          <span className={`dbg-badge ${cm.applies ? 'dbg-badge-block' : 'dbg-badge-neutral'}`}>
                            {cm.category_name}
                          </span>
                          <code>{cm.matched_domain}</code>
                          <span className="dbg-match-meta">{cm.scope}</span>
                          <span className="dbg-match-url" title={cm.feed_url}>
                            {cm.feed_url}
                          </span>
                        </div>
                      ))}
                    </div>
                  )}

                  {/* Blocklist feed matches */}
                  {step.list_matches && step.list_matches.length > 0 && (
                    <div className="dbg-match-list">
                      {step.list_matches.map((lm) => (
                        <div key={`${lm.list_id}-${lm.matched_domain}`} className="dbg-match-item">
                          <code>{lm.matched_domain}</code>
                          <span className="dbg-match-url" title={lm.url}>
                            {lm.url}
                          </span>
                        </div>
                      ))}
                    </div>
                  )}

                  {/* Local DNS matches */}
                  {step.local_match?.records && step.local_match.records.length > 0 && (
                    <div className="dbg-match-list">
                      {step.local_match.records.map((rec) => (
                        <div key={rec.id} className="dbg-match-item">
                          <span className="qtype-badge">{rec.type}</span>
                          <code>{rec.name}</code>
                          <span className="dbg-match-meta">→</span>
                          <code>{rec.value}</code>
                          {rec.ttl ? <span className="dbg-match-meta">TTL {rec.ttl}s</span> : null}
                        </div>
                      ))}
                    </div>
                  )}

                  {step.local_match?.ptr_names && step.local_match.ptr_names.length > 0 && (
                    <div className="dbg-answer-chips">
                      {step.local_match.ptr_names.map((ptr) => (
                        <code key={ptr} className="dbg-answer-chip">
                          {ptr}
                        </code>
                      ))}
                    </div>
                  )}

                  {/* Cached answers */}
                  {step.answers && step.answers.length > 0 && (
                    <div className="dbg-answer-chips">
                      {step.answers.map((ans) => (
                        <code key={ans} className="dbg-answer-chip">
                          {ans}
                        </code>
                      ))}
                    </div>
                  )}
                </div>
              </li>
            )
          })}
        </ol>
      </div>
    </div>
  )
}
