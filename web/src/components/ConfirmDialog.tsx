import { createContext, useCallback, useContext, useRef, useState } from 'react'
import { AlertTriangle } from 'lucide-react'
import Modal from './Modal'

export interface ConfirmOptions {
  title: string
  message: string
  confirmLabel?: string
  cancelLabel?: string
  tone?: 'danger' | 'warning' | 'primary'
}

type ConfirmFn = (opts: ConfirmOptions) => Promise<boolean>

const ConfirmContext = createContext<ConfirmFn | null>(null)

export function ConfirmProvider({ children }: { children: React.ReactNode }) {
  const [opts, setOpts] = useState<ConfirmOptions | null>(null)
  const resolverRef = useRef<((value: boolean) => void) | null>(null)

  const confirm = useCallback((next: ConfirmOptions) => {
    // If another confirm was somehow open, resolve it false first
    if (resolverRef.current) {
      resolverRef.current(false)
      resolverRef.current = null
    }
    setOpts(next)
    return new Promise<boolean>((resolve) => {
      resolverRef.current = resolve
    })
  }, [])

  const close = useCallback((result: boolean) => {
    setOpts(null)
    const resolve = resolverRef.current
    resolverRef.current = null
    resolve?.(result)
  }, [])

  const tone = opts?.tone ?? 'danger'
  const iconColor = tone === 'danger' ? 'var(--block)' : 'var(--warning)'
  const confirmBtnClass = tone === 'primary' ? 'btn btn-primary' : 'btn btn-danger'

  return (
    <ConfirmContext.Provider value={confirm}>
      {children}
      <Modal
        isOpen={!!opts}
        onClose={() => close(false)}
        title={opts?.title ?? 'Confirm Action'}
        maxWidth="460px"
      >
        <div className="confirm-dialog-content">
          <div className="confirm-dialog-lead">
            <div className="confirm-warning-icon">
              <AlertTriangle size={24} color={iconColor} />
            </div>
            <p className="modal-description" style={{ margin: 0 }}>
              {opts?.message}
            </p>
          </div>
          <div className="modal-actions">
            <button type="button" className="btn btn-secondary" onClick={() => close(false)}>
              {opts?.cancelLabel ?? 'Cancel'}
            </button>
            <button type="button" className={confirmBtnClass} onClick={() => close(true)}>
              {opts?.confirmLabel ?? 'Confirm'}
            </button>
          </div>
        </div>
      </Modal>
    </ConfirmContext.Provider>
  )
}

export function useConfirm(): ConfirmFn {
  const ctx = useContext(ConfirmContext)
  if (!ctx) {
    throw new Error('useConfirm must be used within ConfirmProvider')
  }
  return ctx
}
