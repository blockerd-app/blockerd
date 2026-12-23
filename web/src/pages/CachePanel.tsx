import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../api'
import { useToast } from '../components/Toast'
import Modal from '../components/Modal'
import { Database, Trash2, Globe, AlertTriangle } from 'lucide-react'

// Admin controls for the DNS answer cache.
export default function CachePanel() {
  const qc = useQueryClient()
  const toast = useToast()
  const info = useQuery({ queryKey: ['cache'], queryFn: api.cacheInfo, refetchInterval: 5000 })
  const [host, setHost] = useState('')
  const [sub, setSub] = useState(false)
  const [confirmFlush, setConfirmFlush] = useState(false)

  const done = (n: number, what: string) => {
    toast.success(`Removed ${n.toLocaleString()} cached ${n === 1 ? 'answer' : 'answers'} ${what}.`)
    qc.invalidateQueries({ queryKey: ['cache'] })
    qc.invalidateQueries({ queryKey: ['summary'] })
  }

  const flush = useMutation({
    mutationFn: api.flushCache,
    onSuccess: (r) => {
      setConfirmFlush(false)
      done(r.removed, 'from the entire cache')
    },
    onError: (err: Error) => {
      toast.error(err.message || 'Failed to flush cache')
    },
  })

  const clear = useMutation({
    mutationFn: () => api.clearHost(host.trim(), { subdomains: sub }),
    onSuccess: (r) => {
      done(r.removed, `for ${host.trim()}${sub ? ' and its subdomains' : ''}`)
      setHost('')
    },
    onError: (err: Error) => {
      toast.error(err.message || 'Failed to clear host')
    },
  })

  return (
    <section className="panel cache-panel">
      <div className="panel-header">
        <div className="panel-title-group">
          <div className="panel-icon-badge">
            <Database size={18} />
          </div>
          <div>
            <h2>DNS Resolver Cache</h2>
            <p className="panel-subtitle">
              Inspect and evict in-memory cached responses to force fresh upstream lookups
            </p>
          </div>
        </div>
        {info.data !== undefined && (
          <div className="cache-stats-badge">
            <span className="stat-num">{info.data.entries.toLocaleString()}</span>
            <span className="stat-label">cached records</span>
          </div>
        )}
      </div>

      <div className="cache-action-row">
        <div className="cache-input-group">
          <Globe size={16} className="input-icon" />
          <input
            type="text"
            className="cache-input"
            placeholder="Host to purge (e.g. example.com)"
            value={host}
            onChange={(e) => setHost(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && host.trim() && !clear.isPending) {
                clear.mutate()
              }
            }}
          />
        </div>

        <label className="checkbox-chip">
          <input
            type="checkbox"
            checked={sub}
            onChange={(e) => setSub(e.target.checked)}
          />
          <span>Include subdomains</span>
        </label>

        <button
          className="btn btn-secondary"
          disabled={!host.trim() || clear.isPending}
          onClick={() => clear.mutate()}
        >
          {clear.isPending ? 'Clearing…' : 'Purge host'}
        </button>

        <button
          className="btn btn-danger-outline"
          onClick={() => setConfirmFlush(true)}
          disabled={flush.isPending}
        >
          <Trash2 size={15} />
          Flush all cache
        </button>
      </div>

      <Modal
        isOpen={confirmFlush}
        onClose={() => setConfirmFlush(false)}
        title="Flush Entire DNS Cache?"
      >
        <div className="confirm-dialog-content">
          <div className="confirm-warning-icon">
            <AlertTriangle size={36} color="var(--block)" />
          </div>
          <p>
            This will immediately evict all <strong>{info.data?.entries.toLocaleString() ?? ''}</strong> cached
            DNS records. Subsequent queries will query upstream resolvers until the cache warms back up.
          </p>
          <div className="modal-actions">
            <button
              className="btn btn-secondary"
              onClick={() => setConfirmFlush(false)}
              disabled={flush.isPending}
            >
              Cancel
            </button>
            <button
              className="btn btn-danger"
              onClick={() => flush.mutate()}
              disabled={flush.isPending}
            >
              {flush.isPending ? 'Flushing…' : 'Yes, Flush Cache'}
            </button>
          </div>
        </div>
      </Modal>
    </section>
  )
}
