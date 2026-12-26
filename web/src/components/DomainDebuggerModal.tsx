import { useEffect, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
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
    placeholderData: keepPreviousData,
    queryFn: () =>
      api.debugDomain({
        domain: target!.domain,
        client: target?.client || undefined,
        qtype,
        resolve,
      }),
  })

  const clientDisplay = debugQ.data?.client_name || target?.client || ''
  const subtitle = clientDisplay ? `Trace for ${clientDisplay}` : 'Global policy trace'

  const headerActions = (
    <>
      <label className="dbg-header-record">
        <span>Record</span>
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
      </label>
      <button
        type="button"
        className="btn btn-sm btn-secondary dbg-retest-btn-labeled"
        disabled={debugQ.isFetching}
        onClick={() => debugQ.refetch()}
        title="Re-test domain trace"
      >
        <RefreshCw size={12} className={debugQ.isFetching ? 'spin' : ''} />
        <span>Re-test</span>
      </button>
    </>
  )

  return (
    <Modal
      isOpen={!!target}
      onClose={onClose}
      title={target?.domain || 'Domain Trace'}
      subtitle={subtitle}
      maxWidth="660px"
      maxHeight="80vh"
      bodyClassName="modal-body-dbg-v2"
      headerActions={headerActions}
    >
      <div className="dbg-modal-v2-body">
        {debugQ.isLoading && !debugQ.data && (
          <div className="loading-container" style={{ minHeight: 200 }}>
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
            compact
            probeEnabled={resolve}
            probeLoading={debugQ.isFetching && resolve}
            onRunProbe={() => setResolve(true)}
            onRefresh={() => debugQ.refetch()}
          />
        )}
      </div>
    </Modal>
  )
}
