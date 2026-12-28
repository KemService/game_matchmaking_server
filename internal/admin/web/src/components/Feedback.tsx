import type { ReactNode } from 'react'
import { Badge, Modal, Notice, type Tone } from './ui'

export function ErrorMessage({ message }: { message?: string | null }) {
  return message ? <Notice tone="bad">{message}</Notice> : null
}

export function SuccessMessage({ message }: { message?: string | null }) {
  return message ? <Notice tone="ok">{message}</Notice> : null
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
    <Modal title={<strong>{title}</strong>} onClose={() => { if (!busy) onCancel() }}>
      <div>{message}</div>
      <ErrorMessage message={error} />
      <div className="actions actions-end">
        <button type="button" className="button" onClick={onCancel} disabled={busy}>
          Cancel
        </button>
        <button type="button" className={danger ? 'button danger' : 'button primary'} onClick={onConfirm} disabled={busy}>
          {busy ? 'Working…' : confirmLabel}
        </button>
      </div>
    </Modal>
  )
}

const statuses: Record<string, [label: string, tone: Tone]> = {
  enabled: ['Enabled', 'ok'],
  disabled: ['Disabled', 'neutral'],
  online: ['Online', 'ok'],
  offline: ['Offline', 'bad'],
  pending: ['Pending', 'warn'],
  active: ['Active', 'ok'],
  revoked: ['Revoked', 'neutral'],
  unresponsive: ['Unresponsive', 'bad'],
  cooldown: ['Cooldown', 'warn'],
  verification_pending: ['Verification pending', 'warn'],
}

export function StatusBadge({ status }: { status: string }) {
  const [label, tone] = statuses[status] ?? [status, 'neutral' as const]
  return <Badge tone={tone}>{label}</Badge>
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
