import { useEffect, useRef, type InputHTMLAttributes, type KeyboardEvent, type MouseEvent, type ReactNode } from 'react'
import { Ban, CircleAlert, CircleCheck, Clock, Inbox, LoaderCircle, TriangleAlert, X, type LucideIcon } from 'lucide-react'

export function PageHeader({ icon: Icon, title, children }: { icon: LucideIcon; title: ReactNode; children?: ReactNode }) {
  return (
    <div className="page-header">
      <h1><span className="page-icon"><Icon size={20} /></span>{title}</h1>
      <div className="page-actions">{children}</div>
    </div>
  )
}

export function Table({ head, children }: { head: ReactNode[]; children: ReactNode }) {
  return (
    <div className="table-wrap">
      <table>
        <thead><tr>{head.map((h, i) => <th key={i}>{h}</th>)}</tr></thead>
        <tbody>{children}</tbody>
      </table>
    </div>
  )
}

// Row bấm được bằng chuột lẫn bàn phím; nút và link bên trong dòng không kích hoạt dòng.
export function Row({ onOpen, children }: { onOpen: () => void; children: ReactNode }) {
  const onClick = (e: MouseEvent) => {
    if (!(e.target as Element).closest('a, button, input, select, label')) onOpen()
  }
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.target !== e.currentTarget || (e.key !== 'Enter' && e.key !== ' ')) return
    e.preventDefault()
    onOpen()
  }
  return <tr className="clickable" tabIndex={0} onClick={onClick} onKeyDown={onKeyDown}>{children}</tr>
}

type DialogProps = { title: ReactNode; onClose: () => void; children: ReactNode; wide?: boolean }

// Dùng <dialog> native để có sẵn phím Esc và giữ focus bên trong.
// onClose chỉ là yêu cầu đóng: bên gọi có thể bỏ qua khi đang lưu.
function Dialog({ kind, title, onClose, wide, children }: DialogProps & { kind: 'drawer' | 'modal' }) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const dialog = ref.current!
    dialog.showModal()
    return () => dialog.close()
  }, [])
  return (
    <dialog ref={ref} className={wide ? `${kind} wide` : kind}
      onCancel={(e) => {
        if (e.target !== e.currentTarget) return
        e.preventDefault()
        onClose()
      }}
      onClose={(e) => {
        const dialog = e.currentTarget
        // Sự kiện close đến trễ, bỏ qua nếu dialog đã được mở lại (StrictMode).
        if (e.target !== dialog || dialog.open) return
        onClose()
        // Trình duyệt vẫn đóng được khi bấm Esc lần hai; mở lại nếu bên gọi giữ dialog.
        setTimeout(() => { if (dialog.isConnected && !dialog.open) dialog.showModal() })
      }}
      onMouseDown={(e) => { if (e.target === e.currentTarget) onClose() }}>
      <div className="dialog-inner">
        <div className="dialog-head">
          <div className="dialog-title">{title}</div>
          <button type="button" className="icon-button" aria-label="Close" title="Close" onClick={onClose}><X size={18} /></button>
        </div>
        <div className="dialog-body">{children}</div>
      </div>
    </dialog>
  )
}

export const Drawer = (props: DialogProps) => <Dialog kind="drawer" {...props} />
export const Modal = (props: DialogProps) => <Dialog kind="modal" {...props} />

export function Avatar({ name, large }: { name: string; large?: boolean }) {
  return <span className={large ? 'avatar large' : 'avatar'} aria-hidden="true">{name.slice(0, 1)}</span>
}

// Ô đầu bảng: avatar (hoặc icon), tên chính và dòng phụ.
export function Identity({ name, sub, large, icon: Icon }: { name: string; sub?: ReactNode; large?: boolean; icon?: LucideIcon }) {
  return (
    <span className="identity">
      {Icon ? <span className={large ? 'avatar large' : 'avatar'} aria-hidden="true"><Icon size={16} /></span>
        : <Avatar name={name} large={large} />}
      <span>
        <strong>{name}</strong>
        {sub && <span className="muted">{sub}</span>}
      </span>
    </span>
  )
}

export function Facts({ items }: { items: readonly (readonly [string, ReactNode])[] }) {
  return (
    <dl className="facts">
      {items.map(([label, value]) => [<dt key={label}>{label}</dt>, <dd key={label + ':value'}>{value}</dd>])}
    </dl>
  )
}

export function EmptyState({ icon: Icon = Inbox, children }: { icon?: LucideIcon; children: ReactNode }) {
  return (
    <div className="empty">
      <Icon size={32} strokeWidth={1.5} />
      <p>{children}</p>
    </div>
  )
}

export const Loading = () => <p className="loading"><LoaderCircle size={16} className="spin" />Loading…</p>

const noticeIcons = { ok: CircleCheck, warn: TriangleAlert, bad: CircleAlert }

export function Notice({ tone, children }: { tone: keyof typeof noticeIcons; children: ReactNode }) {
  const Icon = noticeIcons[tone]
  return (
    <div className={'notice ' + tone} role={tone === 'bad' ? 'alert' : 'status'}>
      <Icon size={16} /><span>{children}</span>
    </div>
  )
}

export function Switch({ label, checked, disabled, onChange }: {
  label: string; checked: boolean; disabled?: boolean; onChange: (v: boolean) => void
}) {
  return (
    <button type="button" role="switch" aria-checked={checked} disabled={disabled} className="switch"
      onClick={() => onChange(!checked)}>
      <span className="track" aria-hidden="true"><span className="thumb" /></span>
      <span>{label}</span>
    </button>
  )
}

const toneIcons = { neutral: null, ok: CircleCheck, warn: Clock, bad: Ban }
export type Tone = keyof typeof toneIcons

export function Badge({ tone = 'neutral', icon, children }: { tone?: Tone; icon?: LucideIcon; children: ReactNode }) {
  const Icon = icon ?? toneIcons[tone]
  return <span className={'badge ' + tone}>{Icon && <Icon size={12} />}{children}</span>
}

export function Field({ label, icon: Icon, hint, ...props }: {
  label: string; icon?: LucideIcon; hint?: string
} & InputHTMLAttributes<HTMLInputElement>) {
  return (
    <label className="field">
      <span>{label}</span>
      <span className={Icon ? 'input-icon' : undefined}>
        {Icon && <Icon size={16} />}
        <input {...props} />
      </span>
      {hint && <span className="small">{hint}</span>}
    </label>
  )
}
