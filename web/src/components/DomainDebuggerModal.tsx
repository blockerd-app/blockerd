import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { api } from '../api'
import Modal from './Modal'
import DomainDebuggerView from './DomainDebuggerView'
import { RefreshCw } from 'lucide-react'

const QTYPES = ['A', 'AAAA', 'CNAME', 'HTTPS', 'TXT', 'MX', 'PTR'] as const

interface DomainDebuggerModalProps {
  target: { domain: string; qtype?: string; client?: string } | null
  readOnly?: boolean
  admin?: boolean
  onClose: () => void
}

export default function DomainDebuggerModal({
  target,
  readOnly = false,
  admin = true,
  onClose,
}: DomainDebuggerModalProps) {
  const [qtype, setQtype] = useState(target?.qtype || 'A')
  const [resolve, setResolve] = useState(false)

  useEffect(() => {
    if (target) {
      setQtype(target.qtype || 'A')
      setResolve(false)
    }
  }, [target])

  const debugQ = useQuery({
    queryKey: ['debug-domain-modal', target?.domain, target?.client, qtype, resolve],
    enabled: !!target?.domain,
    queryFn: () =>
      api.debugDomain({
        domain: target!.domain,
        client: target?.client || undefined,
        qtype,
        resolve,
      }),
  })

  return (
    <Modal
      isOpen={!!target}
      onClose={onClose}
      title={target ? `Domain Trace — ${target.domain}` : 'Domain Debugger'}
      maxWidth="760px"
      maxHeight="75vh"
    >
      <div className="dbg-modal-body">
        <div className="dbg-modal-bar">
          <div className="dbg-modal-controls">
            <select
              className="select-input dbg-qtype-select"
              aria-label="DNS record type"
              value={qtype}
              onChange={(e) => setQtype(e.target.value)}
            >
              {QTYPES.map((t) => (
                <option key={t} value={t}>
                  {t}
                </option>
              ))}
            </select>
            <label className="checkbox-chip">
              <input
                type="checkbox"
                checked={resolve}
                onChange={(e) => setResolve(e.target.checked)}
              />
              <span>Include live upstream DNS probe</span>
            </label>
          </div>
          <button
            type="button"
            className="btn btn-sm btn-secondary"
            disabled={debugQ.isFetching}
            onClick={() => debugQ.refetch()}
          >
            <RefreshCw size={13} className={debugQ.isFetching ? 'spin' : ''} />
            <span>Re-test</span>
          </button>
        </div>

        {debugQ.isLoading && (
          <div className="loading-container" style={{ minHeight: 160 }}>
            <div className="loading-spinner" />
            <p className="loading-text">Tracing domain evaluation pipeline…</p>
          </div>
        )}

        {debugQ.isError && (
          <p className="error">{(debugQ.error as Error).message || 'Failed to trace domain'}</p>
        )}

        {debugQ.data && (
          <DomainDebuggerView
            result={debugQ.data}
            readOnly={readOnly}
            admin={admin}
            onRefresh={() => debugQ.refetch()}
          />
        )}
      </div>
    </Modal>
  )
}
