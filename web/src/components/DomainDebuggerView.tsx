import { useEffect, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { api, DebugDomainResult, DebugStep } from '../api'
import { useToast } from './Toast'
import {
  CheckCircle2,
  XCircle,
  MinusCircle,
  Zap,
  Globe,
  PauseCircle,
  RotateCcw,
  AlertTriangle,
  ChevronRight,
  Radio,
} from 'lucide-react'

interface DomainDebuggerViewProps {
  result: DebugDomainResult
  readOnly?: boolean
  admin?: boolean
  compact?: boolean
  probeEnabled?: boolean
  probeLoading?: boolean
  onRunProbe?: () => void
  onRefresh: () => void
}

function isIPAddress(s: string): boolean {
  return /^\d{1,3}(\.\d{1,3}){3}$/.test(s) || s.includes(':')
}

function isMatchedStep(step: DebugStep): boolean {
  return (
    step.status === 'block' ||
    step.status === 'allow' ||
    step.status === 'local' ||
    step.status === 'paused' ||
    step.status === 'hit' ||
    !!step.overridden
  )
}

function heroHeadline(result: DebugDomainResult, decisive?: DebugStep): string {
  if (result.verdict === 'paused') return 'Protection is currently paused'
  if (result.verdict === 'local') return 'Answered by Local DNS'
  if (result.verdict === 'blocked') {
    switch (decisive?.stage) {
      case 'custom_deny':
      case 'deny_rules':
        return 'Blocked by your deny list'
      case 'blocklists':
      case 'gravity':
        return 'Blocked by blocklist feeds'
      case 'categories':
        return 'Blocked by content category'
      case 'services':
      case 'apps':
        return 'Blocked by app & service rules'
      case 'schedules':
        return 'Blocked by an active schedule'
      case 'canary':
        return 'Blocked by bypass protection'
      default:
        return decisive?.label ? `Blocked by ${decisive.label.toLowerCase()}` : 'Blocked by DNS filter'
    }
  }
  if (decisive?.status === 'allow') return 'Allowed by your allow list'
  if (decisive?.stage === 'cache' && decisive.status === 'hit') return 'Allowed — served from cache'
  return 'Allowed — forwarded to upstream'
}

function decisiveTagline(step: DebugStep): string {
  if (step.overridden) return `${step.label}: matched (overridden)`
  switch (step.status) {
    case 'block':
      return `${step.label}: blocked here`
    case 'allow':
      return `${step.label}: allowed here`
    case 'local':
      return `${step.label}: answered here`
    case 'paused':
      return `${step.label}: paused here`
    case 'hit':
      return `${step.label}: cache hit`
    default:
      return step.label
  }
}

function stepBadge(step: DebugStep): { label: string; cls: string } {
  if (step.overridden) return { label: 'Overridden', cls: 'dbg-badge-overridden' }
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
  if (step.overridden) return <AlertTriangle size={14} className="dbg-step-icon overridden" />
  switch (step.status) {
    case 'block':
      return <XCircle size={14} className="dbg-step-icon block" />
    case 'allow':
      return <CheckCircle2 size={14} className="dbg-step-icon allow" />
    case 'local':
      return <Globe size={14} className="dbg-step-icon local" />
    case 'paused':
      return <PauseCircle size={14} className="dbg-step-icon warn" />
    case 'hit':
      return <Zap size={14} className="dbg-step-icon local" />
    default:
      return <MinusCircle size={14} className="dbg-step-icon neutral" />
  }
}

type StepRun =
  | { kind: 'match'; step: DebugStep; priority: number }
  | { kind: 'miss_group'; id: string; items: Array<{ step: DebugStep; priority: number }> }

function groupStepsIntoRuns(steps: DebugStep[]): StepRun[] {
  const runs: StepRun[] = []
  let pending: Array<{ step: DebugStep; priority: number }> = []
  let groupIdx = 0

  const flush = () => {
    if (pending.length > 0) {
      runs.push({ kind: 'miss_group', id: `miss-${groupIdx++}`, items: pending })
      pending = []
    }
  }

  steps.forEach((step, idx) => {
    const priority = idx + 1
    if (isMatchedStep(step)) {
      flush()
      runs.push({ kind: 'match', step, priority })
    } else {
      pending.push({ step, priority })
    }
  })
  flush()
  return runs
}

export default function DomainDebuggerView({
  result,
  readOnly = false,
  admin = true,
  compact = false,
  probeEnabled,
  probeLoading = false,
  onRunProbe,
  onRefresh,
}: DomainDebuggerViewProps) {
  const qc = useQueryClient()
  const toast = useToast()
  const [expandedGroups, setExpandedGroups] = useState<Record<string, boolean>>({})

  useEffect(() => {
    setExpandedGroups({})
  }, [result.domain, result.qtype, result.client_id])

  const addRule = useMutation({
    mutationFn: (opts: { kind: 'allow' | 'deny'; global?: boolean }) => {
      if (admin && result.client_id && !opts.global) {
        return api.addRule({
          domain: result.domain,
          kind: opts.kind,
          scope: 'clients',
          clients: [result.client_id],
        })
      }
      return api.addRule({
        domain: result.domain,
        kind: opts.kind,
        scope: admin ? 'all' : 'self',
      })
    },
    onSuccess: (_, vars) => {
      const scopeText =
        !vars.global && result.client_name
          ? ` for ${result.client_name}`
          : admin
            ? ' globally'
            : ''
      toast.success(
        `${vars.kind === 'allow' ? 'Allow' : 'Deny'} rule added for ${result.domain}${scopeText}`,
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

  const verdictCls =
    result.verdict === 'blocked'
      ? 'blocked'
      : result.verdict === 'local'
        ? 'local'
        : result.verdict === 'paused'
          ? 'paused'
          : 'allowed'

  const decisive =
    result.steps.find(
      (s) =>
        !s.overridden &&
        (s.status === 'block' ||
          s.status === 'allow' ||
          s.status === 'local' ||
          s.status === 'paused'),
    ) ?? result.steps.find((s) => s.stage === 'cache' && s.status === 'hit')

  const hasCacheHit = result.steps.some((s) => s.stage === 'cache' && s.status === 'hit')
  const runs = groupStepsIntoRuns(result.steps)
  const hasAnyMatch = runs.some((r) => r.kind === 'match')

  const toggleGroup = (id: string) =>
    setExpandedGroups((prev) => ({ ...prev, [id]: !prev[id] }))

  const isBlocked = result.verdict === 'blocked'
  const hasClientScope = Boolean(admin && result.client_id && result.client_name)

  // Format upstream probe answers into CNAME chain vs IP list
  const res = result.resolution
  const answers = res?.answers ?? []
  const ipAnswers = answers.filter(isIPAddress)
  const hostAnswers = answers.filter((a) => !isIPAddress(a))
  const isAddrQuery = result.qtype === 'A' || result.qtype === 'AAAA'
  const noAddrForQuery =
    res && !res.error && res.rcode === 'NOERROR' && isAddrQuery && ipAnswers.length === 0

  return (
    <div className="dbg-v2">
      {/* 1. Hero Verdict Card */}
      <div className={`dbg-hero-card ${verdictCls}`}>
        <div className="dbg-hero-head">
          <h3 className={`dbg-hero-title ${verdictCls}`}>{heroHeadline(result, decisive)}</h3>
          {!compact && (
            <div className="dbg-hero-meta-inline">
              <code>{result.domain}</code>
              <span className="qtype-badge">{result.qtype}</span>
              {result.client_name && (
                <span className="dbg-verdict-client">Client: {result.client_name}</span>
              )}
            </div>
          )}
        </div>

        <p className="dbg-hero-summary">{result.summary}</p>

        {!readOnly && (
          <div className="dbg-hero-actions">
            {isBlocked ? (
              <>
                <button
                  type="button"
                  className="btn dbg-hero-cta allow"
                  disabled={addRule.isPending}
                  onClick={() => addRule.mutate({ kind: 'allow' })}
                >
                  Allow{result.client_name ? ` for ${result.client_name}` : ''}
                </button>
                {hasClientScope && (
                  <button
                    type="button"
                    className="btn btn-secondary dbg-hero-secondary"
                    disabled={addRule.isPending}
                    onClick={() => addRule.mutate({ kind: 'allow', global: true })}
                  >
                    Allow globally
                  </button>
                )}
              </>
            ) : (
              <>
                <button
                  type="button"
                  className="btn dbg-hero-cta block"
                  disabled={addRule.isPending}
                  onClick={() => addRule.mutate({ kind: 'deny' })}
                >
                  Block{result.client_name ? ` for ${result.client_name}` : ''}
                </button>
                {hasClientScope && (
                  <button
                    type="button"
                    className="btn btn-secondary dbg-hero-secondary"
                    disabled={addRule.isPending}
                    onClick={() => addRule.mutate({ kind: 'deny', global: true })}
                  >
                    Block globally
                  </button>
                )}
              </>
            )}

            {admin && hasCacheHit && (
              <button
                type="button"
                className="btn btn-secondary dbg-hero-secondary"
                disabled={purgeCache.isPending}
                onClick={() => purgeCache.mutate()}
              >
                <RotateCcw size={13} />
                <span>Purge cache</span>
              </button>
            )}
          </div>
        )}

        {!readOnly && hasClientScope && (
          <p className="dbg-hero-footnote">
            {isBlocked
              ? 'Adds an exception for this device only. Other clients stay blocked.'
              : 'Blocks this domain for this device only. Other clients stay unaffected.'}
          </p>
        )}
      </div>

      {/* 2. How this was decided */}
      <div className="dbg-decided-card">
        <div className="dbg-decided-header">
          <span className="dbg-decided-title">How this was decided</span>
          {result.suffixes_checked && result.suffixes_checked.length > 1 && (
            <span className="dbg-suffixes">
              Checked:{' '}
              {result.suffixes_checked.map((s, i) => (
                <span key={s}>
                  {i > 0 && <span className="dbg-match-sep"> · </span>}
                  <code>{s}</code>
                </span>
              ))}
            </span>
          )}
        </div>

        <div className="dbg-decided-body">
          {runs.map((run, runIdx) => {
            if (run.kind === 'miss_group') {
              const firstP = run.items[0].priority
              const lastP = run.items[run.items.length - 1].priority
              const isOpen = !!expandedGroups[run.id]
              const isAfter = hasAnyMatch && runIdx > 0 && runs.slice(0, runIdx).some((r) => r.kind === 'match')
              const groupLabel = !hasAnyMatch
                ? `All ${run.items.length} checks: no block rules matched`
                : isAfter
                  ? `${run.items.length} other ${run.items.length === 1 ? 'check' : 'checks'}: no match`
                  : firstP === lastP
                    ? `Step ${firstP}: no match`
                    : `Steps ${firstP}–${lastP}: no match`

              return (
                <div key={run.id} className="dbg-miss-group">
                  <button
                    type="button"
                    className="dbg-miss-toggle"
                    aria-expanded={isOpen}
                    onClick={() => toggleGroup(run.id)}
                  >
                    <ChevronRight
                      size={13}
                      className={`dbg-miss-caret ${isOpen ? 'open' : ''}`}
                    />
                    <span>
                      {groupLabel} <span className="dbg-miss-hint">({isOpen ? 'hide' : 'show'})</span>
                    </span>
                  </button>

                  <div
                    className={`panel-collapse-body dbg-miss-collapse ${isOpen ? '' : 'is-collapsed'}`}
                    aria-hidden={!isOpen}
                  >
                    <div className="panel-collapse-inner">
                      <ol className="dbg-miss-list">
                        {run.items.map(({ step, priority }) => {
                          const badge = stepBadge(step)
                          return (
                            <li key={step.stage} className="dbg-miss-row">
                              <span className="dbg-miss-num">{priority}</span>
                              <StepIcon step={step} />
                              <div className="dbg-miss-text">
                                <span className="dbg-miss-label">{step.label}</span>
                                <span className="dbg-miss-detail">{step.detail}</span>
                              </div>
                              <span className={`dbg-badge ${badge.cls}`}>{badge.label}</span>
                            </li>
                          )
                        })}
                      </ol>
                    </div>
                  </div>
                </div>
              )
            }

            const { step, priority } = run
            const tone = step.overridden
              ? 'warn'
              : step.status === 'block'
                ? 'block'
                : step.status === 'allow'
                  ? 'allow'
                  : step.status === 'paused'
                    ? 'warn'
                    : 'local'

            return (
              <div key={step.stage} className={`dbg-decided-hit ${tone}`}>
                <span className={`dbg-hit-num ${tone}`}>{priority}</span>
                <div className="dbg-hit-content">
                  <div className="dbg-hit-title">{decisiveTagline(step)}</div>
                  <div className="dbg-hit-detail">{step.detail}</div>

                  {step.rule_matches && step.rule_matches.length > 0 && (
                    <div className={`dbg-match-list ${step.status}`}>
                      {step.rule_matches.map((m) => (
                        <div key={m.id} className="dbg-match-item">
                          <code className="dbg-match-primary">{m.pattern}</code>
                          <span className="dbg-match-tags">
                            <span>{m.type}</span>
                            <span className="dbg-match-sep">·</span>
                            <span>{m.scope}</span>
                            {m.matched_on && m.matched_on !== result.domain && (
                              <>
                                <span className="dbg-match-sep">·</span>
                                <span>
                                  via <code>{m.matched_on}</code>
                                </span>
                              </>
                            )}
                          </span>
                        </div>
                      ))}
                    </div>
                  )}

                  {step.category_matches && step.category_matches.length > 0 && (
                    <div className={`dbg-match-list ${step.status}`}>
                      {step.category_matches.map((cm, i) => (
                        <div key={`${cm.category_id}-${i}`} className="dbg-match-item">
                          <span className="dbg-match-primary-group">
                            <span className={`dbg-match-cat ${cm.applies ? 'active' : ''}`}>
                              {cm.category_name}
                            </span>
                            <code className="dbg-match-primary">{cm.matched_domain}</code>
                          </span>
                          <span className="dbg-match-tags">
                            <span>{cm.scope}</span>
                            {cm.feed_url && (
                              <>
                                <span className="dbg-match-sep">·</span>
                                <span className="dbg-match-url" title={cm.feed_url}>
                                  {cm.feed_url.replace(/^https?:\/\//, '')}
                                </span>
                              </>
                            )}
                          </span>
                        </div>
                      ))}
                    </div>
                  )}

                  {step.list_matches && step.list_matches.length > 0 && (
                    <div className={`dbg-match-list ${step.status}`}>
                      {step.list_matches.map((lm) => (
                        <div key={`${lm.list_id}-${lm.matched_domain}`} className="dbg-match-item">
                          <code className="dbg-match-primary">{lm.matched_domain}</code>
                          <span className="dbg-match-url" title={lm.url}>
                            {lm.url.replace(/^https?:\/\//, '')}
                          </span>
                        </div>
                      ))}
                    </div>
                  )}

                  {step.local_match?.records && step.local_match.records.length > 0 && (
                    <div className={`dbg-match-list ${step.status}`}>
                      {step.local_match.records.map((rec) => (
                        <div key={rec.id} className="dbg-match-item">
                          <span className="dbg-match-primary-group">
                            <code className="dbg-match-primary">{rec.name}</code>
                            <span className="dbg-match-sep">→</span>
                            <code className="dbg-match-primary">{rec.value}</code>
                          </span>
                          <span className="dbg-match-tags">
                            <span>{rec.type}</span>
                            {rec.ttl ? (
                              <>
                                <span className="dbg-match-sep">·</span>
                                <span>TTL {rec.ttl}s</span>
                              </>
                            ) : null}
                          </span>
                        </div>
                      ))}
                    </div>
                  )}

                  {step.answers && step.answers.length > 0 && (
                    <div className={`dbg-match-list ${step.status}`}>
                      {step.answers.map((ans) => (
                        <div key={ans} className="dbg-match-item">
                          <code className="dbg-match-primary">{ans}</code>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              </div>
            )
          })}
        </div>
      </div>

      {/* 3. What upstream DNS says (dashed card) */}
      {(res || onRunProbe) && (
        <div className="dbg-upstream-card">
          <div className="dbg-upstream-head">
            <div>
              <div className="dbg-upstream-title">What upstream DNS says</div>
              <div className="dbg-upstream-sub">
                {res
                  ? isBlocked
                    ? 'Live test only. The client did not receive this answer.'
                    : 'Live upstream lookup result.'
                  : 'Run a live upstream check without affecting client logs or cache.'}
              </div>
            </div>
            {!res && onRunProbe && (
              <button
                type="button"
                className="btn btn-sm btn-secondary dbg-run-probe-btn"
                disabled={probeLoading}
                onClick={onRunProbe}
              >
                <Radio size={13} className={probeLoading ? 'spin' : ''} />
                <span>{probeLoading ? 'Probing…' : 'Run live probe'}</span>
              </button>
            )}
            {res && probeEnabled && probeLoading && (
              <span className="dbg-upstream-probing">Probing…</span>
            )}
          </div>

          {res && (
            <div className="dbg-upstream-body">
              {res.error ? (
                <p className="dbg-probe-err">{res.error}</p>
              ) : (
                <>
                  {(hostAnswers.length > 0 || ipAnswers.length > 0) && (
                    <div className="dbg-chain">
                      <div className="dbg-chain-root">{result.domain}</div>
                      {hostAnswers.map((target, idx) => (
                        <div
                          key={target}
                          className="dbg-chain-hop"
                          style={{ paddingLeft: `${idx * 14}px` }}
                        >
                          <span className="dbg-chain-arrow">↳</span>
                          <code>{target}</code>
                        </div>
                      ))}
                      {ipAnswers.map((ip) => (
                        <div
                          key={ip}
                          className="dbg-chain-hop ip"
                          style={{ paddingLeft: `${hostAnswers.length * 14}px` }}
                        >
                          <span className="dbg-chain-arrow">↳</span>
                          <code>{ip}</code>
                        </div>
                      ))}
                    </div>
                  )}

                  {noAddrForQuery ? (
                    <div className="dbg-upstream-warn">
                      No {result.qtype === 'AAAA' ? 'IPv6' : 'IPv4'} address returned for this{' '}
                      {result.qtype} query
                    </div>
                  ) : (
                    answers.length === 0 && (
                      <div className="dbg-upstream-warn">
                        No {result.qtype} records returned
                      </div>
                    )
                  )}

                  <div className="dbg-upstream-meta">
                    {res.rcode || 'UNKNOWN'}
                    {res.upstream ? ` from ${res.upstream}` : ''} in {res.ms.toFixed(1)} ms
                  </div>
                </>
              )}
            </div>
          )}
        </div>
      )}
    </div>
  )
}
