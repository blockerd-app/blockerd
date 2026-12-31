import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, Rule } from '../api'
import { useToast } from '../components/Toast'
import Select from '../components/Select'
import Pagination, { useClientPagination } from '../components/Pagination'
import { ShieldCheck, Plus, Trash2, Globe, Laptop } from 'lucide-react'

// The client's own view: rules that apply to this device.
export default function MyRules() {
  const qc = useQueryClient()
  const toast = useToast()
  const [domain, setDomain] = useState('')
  const [kind, setKind] = useState<Rule['kind']>('deny')
  const rules = useQuery({ queryKey: ['rules'], queryFn: api.rules, refetchInterval: 30000 })

  const done = () => {
    qc.invalidateQueries({ queryKey: ['rules'] })
    qc.invalidateQueries({ queryKey: ['summary'] })
  }

  const add = useMutation({
    mutationFn: () => api.addRule({ domain: domain.trim(), kind, scope: 'self' }),
    onSuccess: () => {
      toast.success(`Rule created: ${kind === 'deny' ? 'Blocked' : 'Allowed'} ${domain.trim()}`)
      setDomain('')
      done()
    },
    onError: (err: Error) => {
      toast.error(err.message || 'Failed to add rule')
    },
  })

  const del = useMutation({
    mutationFn: api.deleteRule,
    onSuccess: () => {
      toast.info('Rule removed')
      done()
    },
  })

  const pager = useClientPagination(rules.data ?? [], 'my-rules', 10)

  return (
    <section className="panel">
      <div className="panel-header">
        <div className="panel-title-group">
          <div className="panel-icon-badge">
            <ShieldCheck size={18} />
          </div>
          <div>
            <h2>My Device Rules</h2>
            <p className="panel-subtitle">Custom filtering rules applied specifically to this device</p>
          </div>
        </div>
      </div>

      <p className="hint">
        Rules you add here apply to this device only. Use <code>example.com</code>, <code>*.example.com</code> or <code>/regex/</code>.
      </p>

      <div className="bar">
        <input
          className="grow form-input"
          placeholder="example.com, *.example.com or /regex/"
          value={domain}
          onChange={(e) => setDomain(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && domain.trim() && !add.isPending) {
              add.mutate()
            }
          }}
        />
        <Select
          ariaLabel="Rule action"
          value={kind}
          onChange={(v) => setKind(v as Rule['kind'])}
          options={[
            { value: 'deny', label: 'Block' },
            { value: 'allow', label: 'Allow' },
          ]}
        />
        <button
          className="btn btn-primary"
          disabled={!domain.trim() || add.isPending}
          onClick={() => add.mutate()}
        >
          <Plus size={14} />
          <span>Add rule</span>
        </button>
      </div>

      {add.error && <p className="error">{(add.error as Error).message}</p>}
      {del.error && <p className="error">{(del.error as Error).message}</p>}

      {!rules.data?.length ? (
        <p className="empty">No rules configured for this device.</p>
      ) : (
        <>
          <div className="table-responsive" style={{ marginTop: 16 }}>
            <table className="modern-table fixed-table">
              <thead>
                <tr>
                  <th className="col-fluid">Pattern</th>
                  <th className="col-badge">Action</th>
                  <th className="col-managed">Managed By</th>
                  <th className="col-actions-1 text-right">Actions</th>
                </tr>
              </thead>
              <tbody>
                {pager.pageItems.map((r) => (
                  <tr key={r.id}>
                    <td className="domain cell-domain col-fluid" title={r.domain}>
                      <code>{r.domain}</code>
                    </td>
                    <td className="col-badge">
                      {r.kind === 'allow' ? (
                        <span className="badge badge-allow">Allow</span>
                      ) : (
                        <span className="badge badge-block">Block</span>
                      )}
                    </td>
                    <td className="col-managed" style={{ whiteSpace: 'nowrap' }}>
                      {r.global ? (
                        <span
                          className="badge badge-neutral"
                          title="Network-wide rule managed by admin"
                        >
                          <Globe size={11} />
                          <span>Network-wide</span>
                        </span>
                      ) : (
                        <span
                          className="badge badge-device"
                          title="Rule managed by this device"
                        >
                          <Laptop size={11} />
                          <span>This device</span>
                        </span>
                      )}
                    </td>
                    <td className="col-actions-1 text-right">
                      {!r.global && (
                        <button
                          className="btn-icon-table ghost"
                          title="Remove rule"
                          onClick={() => del.mutate(r.id)}
                        >
                          <Trash2 size={14} />
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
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
    </section>
  )
}
