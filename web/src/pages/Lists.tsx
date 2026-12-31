import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../api'
import { useToast } from '../components/Toast'
import Pagination, { useClientPagination } from '../components/Pagination'
import { ShieldAlert, Plus, RefreshCw, Trash2, CheckCircle2, AlertCircle } from 'lucide-react'

export default function Lists({ readOnly = false }: { readOnly?: boolean }) {
  const qc = useQueryClient()
  const toast = useToast()
  const [url, setUrl] = useState('')
  const lists = useQuery({ queryKey: ['lists'], queryFn: api.lists, refetchInterval: 30000 })

  const done = () => {
    qc.invalidateQueries({ queryKey: ['lists'] })
    qc.invalidateQueries({ queryKey: ['summary'] })
  }

  const add = useMutation({
    mutationFn: api.addList,
    onSuccess: () => {
      toast.success('Blocklist source added')
      setUrl('')
      done()
    },
    onError: (err: Error) => {
      toast.error(err.message || 'Failed to add blocklist')
    },
  })

  const toggle = useMutation({
    mutationFn: (v: { id: number; on: boolean }) => api.toggleList(v.id, v.on),
    onSuccess: (_, vars) => {
      toast.info(`Blocklist ${vars.on ? 'enabled' : 'disabled'}`)
      done()
    },
  })

  const del = useMutation({
    mutationFn: api.deleteList,
    onSuccess: () => {
      toast.info('Blocklist removed')
      done()
    },
  })

  const refresh = useMutation({
    mutationFn: api.refreshLists,
    onSuccess: () => {
      toast.success('Triggered update for all blocklists')
      done()
    },
  })

  const pager = useClientPagination(lists.data ?? [], 'blocklists', 10)

  return (
    <section className="panel">
      <div className="panel-header">
        <div className="panel-title-group">
          <div className="panel-icon-badge">
            <ShieldAlert size={18} />
          </div>
          <div>
            <h2>Blocklist Subscriptions</h2>
            <p className="panel-subtitle">External hosts lists and ad-blocking rule feeds</p>
          </div>
        </div>
      </div>

      {!readOnly && (
        <div className="bar">
          <input
            className="grow form-input"
            placeholder="https://example.com/hosts.txt"
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && url.trim() && !add.isPending) {
                add.mutate(url.trim())
              }
            }}
          />
          <button
            className="btn btn-primary"
            disabled={!url.trim() || add.isPending}
            onClick={() => add.mutate(url.trim())}
          >
            <Plus size={14} />
            <span>Add blocklist</span>
          </button>
          <button
            className="btn btn-secondary"
            onClick={() => refresh.mutate()}
            disabled={refresh.isPending}
          >
            <RefreshCw size={14} className={refresh.isPending ? 'spin' : ''} />
            <span>Update all now</span>
          </button>
        </div>
      )}

      {add.error && <p className="error">{(add.error as Error).message}</p>}

      {!lists.data?.length ? (
        <p className="empty">No blocklists configured.</p>
      ) : (
        <>
          <div className="table-responsive" style={{ marginTop: 16 }}>
            <table className="modern-table fixed-table">
              <thead>
                <tr>
                  <th className="col-toggle">Enabled</th>
                  <th className="col-fluid">Feed Source URL</th>
                  <th className="col-num num">Rules</th>
                  <th className="col-time-lg">Last Synchronized</th>
                  <th className="col-actions-1 text-right">Actions</th>
                </tr>
              </thead>
              <tbody>
                {pager.pageItems.map((l) => {
                  const isToggling = toggle.isPending && toggle.variables?.id === l.id
                  return (
                  <tr key={l.id}>
                    <td className="col-toggle">
                      <button
                        type="button"
                        role="switch"
                        aria-checked={l.enabled}
                        aria-label={`Enable ${l.url}`}
                        disabled={readOnly || isToggling}
                        className={`switch-toggle ${l.enabled ? 'on' : ''}`}
                        onClick={() => toggle.mutate({ id: l.id, on: !l.enabled })}
                      >
                        <span className="switch-thumb" />
                      </button>
                    </td>
                    <td className="domain cell-domain col-fluid" title={l.url}>
                      <code>{l.url}</code>
                      {l.enabled && l.error && (
                        <div className="error" style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
                          <AlertCircle size={13} />
                          <span>{l.error}</span>
                        </div>
                      )}
                    </td>
                    <td className="col-num num">{l.count.toLocaleString()}</td>
                    <td className="col-time-lg cell-time">
                      {l.updated ? new Date(l.updated * 1000).toLocaleString() : 'Not downloaded yet'}
                    </td>
                    <td className="col-actions-1 text-right">
                      {!readOnly && (
                        <button
                          className="btn-icon-table ghost"
                          title="Remove blocklist"
                          onClick={() => del.mutate(l.id)}
                        >
                          <Trash2 size={14} />
                        </button>
                      )}
                    </td>
                  </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
          <Pagination
            page={pager.page}
            pageSize={pager.pageSize}
            total={pager.total}
            onPageChange={pager.setPage}
            onPageSizeChange={pager.setPageSize}
          />
        </>
      )}

      <p className="credits-footer">
        Default &amp; starter blocklist powered by{" "}
        <a href="https://github.com/StevenBlack/hosts" target="_blank" rel="noreferrer">
          StevenBlack/hosts
        </a>{" "}
        (MIT License).{" "}
        <a href="https://downloads.blockerd.app/lists/CREDITS.txt" target="_blank" rel="noreferrer">
          Blocklist credits &amp; licenses
        </a>
      </p>
    </section>
  )
}
