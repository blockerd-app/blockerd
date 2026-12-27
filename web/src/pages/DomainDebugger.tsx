import { useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { api } from '../api'
import DomainDebuggerView from '../components/DomainDebuggerView'
import { SearchCode, Search, RefreshCw } from 'lucide-react'

const QTYPES = ['A', 'AAAA', 'CNAME', 'HTTPS', 'TXT', 'MX', 'PTR'] as const
const EXAMPLES = ['doubleclick.net', 'ads.google.com', 'mask.icloud.com', 'apple.com']

interface DomainDebuggerProps {
  standalone?: boolean
  readOnly?: boolean
  admin?: boolean
}

export default function DomainDebugger({
  standalone = false,
  readOnly = false,
  admin = true,
}: DomainDebuggerProps) {
  const [domainInput, setDomainInput] = useState('')
  const [client, setClient] = useState('')
  const [qtype, setQtype] = useState<string>('A')
  const [resolve, setResolve] = useState(false)
  const [submitted, setSubmitted] = useState<{
    domain: string
    client: string
    qtype: string
    resolve: boolean
    seq: number
  } | null>(null)

  const clientsQ = useQuery({
    queryKey: ['clients'],
    queryFn: api.clients,
    enabled: !standalone,
    retry: false,
  })

  const debugQ = useQuery({
    queryKey: [
      'debug-domain',
      submitted?.domain,
      submitted?.client,
      submitted?.qtype,
      submitted?.resolve,
      submitted?.seq,
    ],
    enabled: !!submitted?.domain,
    placeholderData: keepPreviousData,
    queryFn: () =>
      api.debugDomain({
        domain: submitted!.domain,
        client: submitted?.client || undefined,
        qtype: submitted?.qtype,
        resolve: submitted?.resolve,
      }),
    retry: false,
  })

  const runTrace = (overrideDomain?: string) => {
    const raw = (overrideDomain ?? domainInput).trim()
    if (!raw) return
    if (overrideDomain !== undefined) {
      setDomainInput(overrideDomain)
    }
    setSubmitted((prev) => ({
      domain: raw,
      client,
      qtype,
      resolve,
      seq: (prev?.seq ?? 0) + 1,
    }))
  }

  return (
    <section className="panel">
      <div className="panel-header">
        <div className="panel-title-group">
          <div className="panel-icon-badge">
            <SearchCode size={18} />
          </div>
          <div>
            <h2>Domain Debugger</h2>
            <p className="panel-subtitle">
              Trace the exact rule, category, blocklist, or local DNS record deciding any domain
            </p>
          </div>
        </div>
      </div>

      <form
        className="dbg-search-form"
        onSubmit={(e) => {
          e.preventDefault()
          runTrace()
        }}
      >
        <div className="dbg-form-row">
          <div className="search-input-wrapper dbg-domain-wrap">
            <Search size={15} className="search-icon" />
            <input
              type="text"
              className="search-input"
              placeholder="Enter domain or URL (e.g. ads.doubleclick.net or https://example.com)…"
              value={domainInput}
              onChange={(e) => setDomainInput(e.target.value)}
            />
            {domainInput && (
              <button
                type="button"
                className="clear-search-btn"
                aria-label="Clear domain"
                onClick={() => setDomainInput('')}
              >
                ×
              </button>
            )}
          </div>

          {!standalone && clientsQ.isSuccess && (
            <select
              className="select-input dbg-client-select"
              aria-label="Test as client"
              value={client}
              onChange={(e) => {
                setClient(e.target.value)
                if (submitted?.domain) {
                  setSubmitted((prev) =>
                    prev ? { ...prev, client: e.target.value, seq: prev.seq + 1 } : null,
                  )
                }
              }}
            >
              <option value="">Global (Any Client)</option>
              {(clientsQ.data ?? []).map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name} ({c.online ? 'Online' : 'Offline'})
                </option>
              ))}
            </select>
          )}

          <select
            className="select-input dbg-qtype-select"
            aria-label="DNS record type"
            value={qtype}
            onChange={(e) => {
              setQtype(e.target.value)
              if (submitted?.domain) {
                setSubmitted((prev) =>
                  prev ? { ...prev, qtype: e.target.value, seq: prev.seq + 1 } : null,
                )
              }
            }}
          >
            {QTYPES.map((t) => (
              <option key={t} value={t}>
                {t}
              </option>
            ))}
          </select>

          <button
            type="submit"
            className="btn btn-primary"
            disabled={!domainInput.trim() || debugQ.isFetching}
          >
            {debugQ.isFetching ? (
              <>
                <RefreshCw size={14} className="spin" />
                <span>Tracing…</span>
              </>
            ) : (
              <>
                <SearchCode size={14} />
                <span>Inspect</span>
              </>
            )}
          </button>
        </div>

        <div className="dbg-form-footer">
          <label className="checkbox-chip">
            <input
              type="checkbox"
              checked={resolve}
              onChange={(e) => {
                setResolve(e.target.checked)
                if (submitted?.domain) {
                  setSubmitted((prev) =>
                    prev ? { ...prev, resolve: e.target.checked, seq: prev.seq + 1 } : null,
                  )
                }
              }}
            />
            <span>Also run live upstream DNS probe (returns resolved IPs &amp; latency)</span>
          </label>

          <div className="dbg-examples">
            <span className="dbg-examples-label">Try:</span>
            {EXAMPLES.map((ex) => (
              <button
                key={ex}
                type="button"
                className="dbg-example-chip"
                onClick={() => runTrace(ex)}
              >
                {ex}
              </button>
            ))}
          </div>
        </div>
      </form>

      {debugQ.isError && (
        <p className="error" style={{ marginTop: 14 }}>
          {(debugQ.error as Error).message || 'Could not inspect domain'}
        </p>
      )}

      {!submitted && (
        <div className="dbg-empty">
          <SearchCode size={28} />
          <p>
            Enter any domain or full URL above to trace every stage of BlockerD&rsquo;s DNS
            pipeline — Local DNS records, pause status, custom allow/deny rules, content
            categories, blocklist subscriptions, and DNS cache.
          </p>
        </div>
      )}

      {debugQ.data && (
        <DomainDebuggerView
          result={debugQ.data}
          readOnly={readOnly}
          admin={admin}
          probeEnabled={!!submitted?.resolve}
          probeLoading={debugQ.isFetching && !!submitted?.resolve}
          onRunProbe={() => {
            setResolve(true)
            setSubmitted((prev) => (prev ? { ...prev, resolve: true, seq: prev.seq + 1 } : null))
          }}
          onRefresh={() => debugQ.refetch()}
        />
      )}
    </section>
  )
}
