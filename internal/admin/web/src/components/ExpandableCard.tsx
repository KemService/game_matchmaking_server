import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { Icon } from './Icons'

export type Field = readonly [label: string, value: ReactNode]

export function Details({ items }: { items: readonly Field[] }) {
  return (
    <dl className="detail-grid">
      {items.map(([label, value]) => (
        <div key={label}>
          <dt>{label}</dt>
          <dd>{value}</dd>
        </div>
      ))}
    </dl>
  )
}

export function CardList({ empty, emptyText, loading, children }: {
  empty: boolean
  emptyText: string
  loading?: boolean
  children: ReactNode
}) {
  if (empty) return <div className="empty-state">{loading ? 'Loading…' : emptyText}</div>
  return <div className="card-list">{children}</div>
}

export function ExpandableCard({ name, title, badges, subtitle, facts, actions, tone, defaultOpen = false, children }: {
  /** Plain-text name of the record, used to label the expand button. */
  name: string
  title: ReactNode
  badges?: ReactNode
  subtitle?: ReactNode
  facts?: readonly Field[]
  actions?: ReactNode
  tone?: 'warn' | 'danger' | 'muted'
  /** Opens the card on first render and scrolls to it (deep links). */
  defaultOpen?: boolean
  /** Without children the card has nothing to expand and shows no toggle. */
  children?: ReactNode
}) {
  const [open, setOpen] = useState(defaultOpen)
  const bodyID = useId()
  const ref = useRef<HTMLElement>(null)

  useEffect(() => {
    if (!defaultOpen) return
    setOpen(true)
    ref.current?.scrollIntoView({ block: 'nearest' })
  }, [defaultOpen])

  return (
    <article ref={ref} className={`xcard${open ? ' is-open' : ''}${tone ? ` xcard-${tone}` : ''}`}>
      <div className="xcard-head">
        <div className="xcard-heading">
          <h3 className="xcard-title">{title}{badges}</h3>
          {subtitle && <div className="xcard-subtitle">{subtitle}</div>}
        </div>
        {children !== undefined && (
          <button type="button" className="xcard-toggle" aria-expanded={open} aria-controls={bodyID}
            aria-label={`${open ? 'Collapse' : 'Expand'} ${name}`} onClick={() => setOpen(!open)}>
            <Icon name="chevron" />
          </button>
        )}
      </div>
      {facts && (
        <dl className="xcard-facts">
          {facts.map(([label, value]) => (
            <div key={label}>
              <dt>{label}</dt>
              <dd>{value}</dd>
            </div>
          ))}
        </dl>
      )}
      {actions && <div className="xcard-actions">{actions}</div>}
      {children !== undefined && <div className="xcard-body" id={bodyID} hidden={!open}>{open && children}</div>}
    </article>
  )
}
