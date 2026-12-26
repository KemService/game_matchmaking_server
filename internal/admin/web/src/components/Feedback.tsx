import { useEffect, useId, useRef, type ReactNode } from 'react'

const modalStack: string[] = []

export function ErrorMessage({ message }: { message?: string | null }) {
  if (!message) return null
  return (
    <div className="alert alert-error" role="alert">
      {message}
    </div>
  )
}

export function SuccessMessage({ message }: { message?: string | null }) {
  if (!message) return null
  return (
    <div className="alert alert-success" role="status">
      {message}
    </div>
  )
}

export function Modal({
  title,
  onClose,
  children,
  wide,
}: {
  title: string
  onClose: () => void
  children: ReactNode
  wide?: boolean
}) {
  const modalID = useId()
  const dialog = useRef<HTMLDivElement>(null)

  // Move focus into the dialog, lock page scroll, and restore both on close.
  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null
    const card = previous?.closest('.xcard')
    const overflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    if (!dialog.current?.contains(document.activeElement)) dialog.current?.focus()
    return () => {
      document.body.style.overflow = overflow
      // The opener may be disabled (ping cooldown, reloading) or removed by now.
      if (previous?.isConnected && !previous.matches(':disabled')) previous.focus()
      else (card?.querySelector<HTMLElement>('.xcard-toggle') ?? document.querySelector<HTMLElement>('main'))?.focus()
    }
  }, [])

  useEffect(() => {
    modalStack.push(modalID)
    return () => {
      const index = modalStack.lastIndexOf(modalID)
      if (index >= 0) modalStack.splice(index, 1)
    }
  }, [modalID])

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (modalStack[modalStack.length - 1] !== modalID) return
      if (event.key === 'Escape') onClose()
      if (event.key !== 'Tab' || !dialog.current) return
      const focusable = Array.from(dialog.current.querySelectorAll<HTMLElement>(
        'button, input, select, textarea, a[href], summary, [tabindex="0"]')).filter((el) => !el.matches(':disabled'))
      const first = focusable[0]
      const last = focusable[focusable.length - 1]
      const active = document.activeElement
      if (!dialog.current.contains(active) || (event.shiftKey && (active === first || active === dialog.current))) {
        event.preventDefault()
        ;(event.shiftKey ? last : first)?.focus()
      } else if (!event.shiftKey && active === last) {
        event.preventDefault()
        first?.focus()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose, modalID])

  return (
    <div className="modal-backdrop" onMouseDown={(event) => event.target === event.currentTarget && onClose()}>
      <div ref={dialog} tabIndex={-1} className={wide ? 'modal modal-wide' : 'modal'} role="dialog" aria-modal="true" aria-label={title}>
        <div className="modal-header">
          <h2>{title}</h2>
          <button type="button" className="btn btn-link" onClick={onClose} aria-label="Close">
            ✕
          </button>
        </div>
        <div className="modal-body">{children}</div>
      </div>
    </div>
  )
}

export function ConfirmDialog({
  title,
  message,
  confirmLabel = 'Confirm',
  danger,
  busy,
  error,
  onConfirm,
  onCancel,
}: {
  title: string
  message: ReactNode
  confirmLabel?: string
  danger?: boolean
  busy?: boolean
  error?: string
  onConfirm: () => void
  onCancel: () => void
}) {
  return (
    <Modal title={title} onClose={onCancel}>
      <div className="confirm-message">{message}</div>
      <ErrorMessage message={error} />
      <div className="actions actions-end">
        <button type="button" className="btn" onClick={onCancel} disabled={busy}>
          Cancel
        </button>
        <button type="button" className={danger ? 'btn btn-danger' : 'btn btn-primary'} onClick={onConfirm} disabled={busy}>
          {busy ? 'Working…' : confirmLabel}
        </button>
      </div>
    </Modal>
  )
}

export function Pagination({
  page,
  pageSize,
  total,
  onChange,
}: {
  page: number
  pageSize: number
  total: number
  onChange: (page: number) => void
}) {
  const pages = Math.max(1, Math.ceil(total / Math.max(1, pageSize)))
  return (
    <div className="pagination">
      <span className="muted">
        {total} total · Page {page}/{pages}
      </span>
      <button type="button" className="btn btn-small" disabled={page <= 1} onClick={() => onChange(page - 1)}>
        Previous
      </button>
      <button type="button" className="btn btn-small" disabled={page >= pages} onClick={() => onChange(page + 1)}>
        Next
      </button>
    </div>
  )
}

const statusLabels: Record<string, string> = {
  enabled: 'Enabled',
  disabled: 'Disabled',
  online: 'Online',
  pending: 'Pending',
  active: 'Active',
  offline: 'Offline',
  manual: 'Manual',
  auto: 'Self-registered',
  unresponsive: 'Unresponsive',
  cooldown: 'Cooldown',
  verification_pending: 'Verification pending',
}

export function statusLabel(status: string): string {
  return statusLabels[status] ?? status
}

export function StatusBadge({ status }: { status: string }) {
  return <span className={`badge badge-${status}`}>{statusLabel(status)}</span>
}

export function formatTime(value: string | null | undefined): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString('en-GB', { hour12: false })
}

export function formatDurationSince(value: string | null | undefined): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  const elapsedMs = Date.now() - date.getTime()
  const totalMinutes = Math.max(0, Math.floor(elapsedMs / 60000))
  const days = Math.floor(totalMinutes / (60 * 24))
  const hours = Math.floor((totalMinutes % (60 * 24)) / 60)
  const minutes = totalMinutes % 60
  const parts: string[] = []
  if (days > 0) parts.push(`${days}d`)
  if (hours > 0 || days > 0) parts.push(`${hours}h`)
  parts.push(`${minutes}m`)
  return parts.join(' ')
}
