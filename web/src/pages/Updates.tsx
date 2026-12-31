import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../api'
import { useToast } from '../components/Toast'
import {
  ArrowUpCircle,
  CheckCircle2,
  ExternalLink,
  RefreshCw,
  AlertCircle,
  Download,
} from 'lucide-react'

export default function Updates({
  readOnly = false,
  onClearDismissed,
}: {
  readOnly?: boolean
  onClearDismissed?: () => void
}) {
  const qc = useQueryClient()
  const toast = useToast()

  const upd = useQuery({
    queryKey: ['update-status'],
    queryFn: api.updateStatus,
    staleTime: 60 * 60 * 1000,
    retry: false,
  })

  const checkNow = useMutation({
    mutationFn: api.checkUpdate,
    onSuccess: (data) => {
      qc.setQueryData(['update-status'], data)
      if (data.error) {
        toast.error(data.error)
      } else if (data.update_available && data.latest_version) {
        onClearDismissed?.()
        toast.info(`BlockerD v${data.latest_version} is available`)
      } else {
        toast.success(`BlockerD v${data.current_version} is up to date`)
      }
    },
    onError: (err: Error) => toast.error(err.message || 'Update check failed'),
  })

  const toggleAuto = useMutation({
    mutationFn: (enabled: boolean) => api.setUpdateCheck(enabled),
    onSuccess: (data) => {
      qc.setQueryData(['update-status'], data)
      toast.success(data.enabled ? 'Automatic daily update checks enabled' : 'Automatic update checks disabled')
    },
    onError: (err: Error) => toast.error(err.message || 'Failed to update setting'),
  })

  const st = upd.data
  const checkedLabel = st?.checked_at
    ? new Date(st.checked_at * 1000).toLocaleString()
    : 'Not checked yet'

  return (
    <div className="updates-page">
      <section className="panel">
        <div className="panel-header">
          <div className="panel-title-group">
            <div className="panel-icon-badge">
              <ArrowUpCircle size={18} />
            </div>
            <div>
              <h2>Software Updates</h2>
              <p className="panel-subtitle">
                Check <code>downloads.blockerd.app</code> once daily for new BlockerD releases
              </p>
            </div>
          </div>

          {!readOnly && (
            <button
              type="button"
              className="btn btn-sm btn-secondary"
              disabled={checkNow.isPending || upd.isFetching}
              onClick={() => checkNow.mutate()}
            >
              <RefreshCw size={14} className={checkNow.isPending ? 'spin' : ''} />
              <span>{checkNow.isPending ? 'Checking…' : 'Check Now'}</span>
            </button>
          )}
        </div>

        <div className={`update-status-card ${st?.update_available ? 'has-update' : ''}`}>
          <div className="update-status-main">
            <div className={`update-status-icon ${st?.update_available ? 'has-update' : 'up-to-date'}`}>
              {st?.update_available ? <ArrowUpCircle size={22} /> : <CheckCircle2 size={22} />}
            </div>
            <div className="update-status-copy">
              <div className="update-status-title-row">
                <strong>
                  {st?.update_available && st.latest_version
                    ? `BlockerD v${st.latest_version} is available`
                    : st?.latest_version
                      ? 'You are up to date'
                      : 'Update status'}
                </strong>
                <span className={`badge ${st?.update_available ? 'badge-allow' : 'badge-neutral'}`}>
                  Installed: v{st?.current_version || 'dev'}
                </span>
              </div>
              <p className="update-status-meta">
                {st?.update_available && st.latest_version
                  ? `Running v${st.current_version} · Latest release is v${st.latest_version} · Checked ${checkedLabel}`
                  : `Last checked: ${checkedLabel}`}
              </p>
            </div>
          </div>

          {st?.update_available && (
            <div className="update-status-actions">
              <a
                href={st.download_url || 'https://blockerd.app/#download'}
                target="_blank"
                rel="noopener noreferrer"
                className="btn btn-primary btn-sm"
              >
                <Download size={14} />
                <span>Download Update</span>
              </a>
              {st.release_notes_url && (
                <a
                  href={st.release_notes_url}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="btn btn-secondary btn-sm"
                >
                  <span>Release Notes</span>
                  <ExternalLink size={13} />
                </a>
              )}
            </div>
          )}
        </div>

        {st?.error && (
          <div className="update-error-note">
            <AlertCircle size={14} />
            <span>{st.error}</span>
          </div>
        )}

        <div className="toggle-setting-row" style={{ marginTop: 14 }}>
          <div>
            <strong>Automatic daily update checks</strong>
            <p className="panel-subtitle" style={{ marginTop: 2 }}>
              Fetches only the public version manifest (<code>downloads.blockerd.app/latest/latest.json</code>) at most once every 24 hours. No device telemetry or browsing data is sent.
            </p>
          </div>
          <button
            type="button"
            role="switch"
            aria-checked={st?.enabled ?? true}
            aria-label="Toggle automatic daily update checks"
            className={`switch-toggle ${(st?.enabled ?? true) ? 'on' : ''}`}
            disabled={readOnly || toggleAuto.isPending || !st}
            onClick={() => toggleAuto.mutate(!(st?.enabled ?? true))}
          >
            <span className="switch-thumb" />
          </button>
        </div>
      </section>
    </div>
  )
}
