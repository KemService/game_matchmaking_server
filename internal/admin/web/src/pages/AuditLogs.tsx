import { useEffect, useState, type FormEvent } from 'react'
import { api, errorMessage } from '../api/client'
import type { AuditLog } from '../api/types'
import { CardList, Details, ExpandableCard } from '../components/ExpandableCard'
import { ErrorMessage, Modal, Pagination, formatTime } from '../components/Feedback'

const PAGE_SIZE = 20

const actions = [
  'auth.login',
  'auth.login_failed',
  'auth.logout',
  'auth.change_password',
  'game.create',
  'game.update',
  'game.delete',
  'registration_key.create',
  'registration_key.revoke',
  'server.create',
  'server.update',
  'server.delete',
  'server.approve',
  'server.ping',
  'server.auto_register',
  'server.deregister',
  'server.auto_offline',
]

interface Filters {
  actor_type: string
  action: string
  target_type: string
  target_id: string
  from: string
  to: string
}

const emptyFilters: Filters = { actor_type: '', action: '', target_type: '', target_id: '', from: '', to: '' }

function toRFC3339(local: string): string | undefined {
  if (!local) return undefined
  const date = new Date(local)
  return Number.isNaN(date.getTime()) ? undefined : date.toISOString()
}

function formatDiff(diff: unknown): string {
  if (diff === null || diff === undefined) return ''
  if (typeof diff === 'object' && Object.keys(diff as object).length === 0) return ''
  try {
    return JSON.stringify(diff, null, 2)
  } catch {
    return String(diff)
  }
}

export function AuditLogs() {
  const [filters, setFilters] = useState<Filters>(emptyFilters)
  const [applied, setApplied] = useState<Filters>(emptyFilters)
  const [page, setPage] = useState(1)
  const [items, setItems] = useState<AuditLog[]>([])
  const [total, setTotal] = useState(0)
  const [pageSize, setPageSize] = useState(PAGE_SIZE)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [selected, setSelected] = useState<AuditLog | null>(null)

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    api
      .auditLogs({
        actor_type: applied.actor_type,
        action: applied.action,
        target_type: applied.target_type,
        target_id: applied.target_id.trim(),
        from: toRFC3339(applied.from),
        to: toRFC3339(applied.to),
        page,
        page_size: PAGE_SIZE,
      })
      .then((result) => {
        if (cancelled) return
        setItems(result.items ?? [])
        setTotal(result.total)
        setPageSize(result.page_size || PAGE_SIZE)
        setError('')
      })
      .catch((err) => {
        if (!cancelled) setError(errorMessage(err))
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [applied, page])

  function apply(event: FormEvent) {
    event.preventDefault()
    setPage(1)
    setApplied(filters)
  }

  function reset() {
    setFilters(emptyFilters)
    setApplied(emptyFilters)
    setPage(1)
  }

  return (
    <div>
      <div className="page-header">
        <h1>Audit Log</h1>
      </div>
      <form className="filters" onSubmit={apply}>
        <label>
          Actor type
          <select value={filters.actor_type} onChange={(e) => setFilters({ ...filters, actor_type: e.target.value })}>
            <option value="">All</option>
            <option value="admin">admin</option>
            <option value="game_server">game_server</option>
            <option value="system">system</option>
          </select>
        </label>
        <label>
          Action
          <select value={filters.action} onChange={(e) => setFilters({ ...filters, action: e.target.value })}>
            <option value="">All</option>
            {actions.map((a) => (
              <option key={a} value={a}>
                {a}
              </option>
            ))}
          </select>
        </label>
        <label>
          Target type
          <select value={filters.target_type} onChange={(e) => setFilters({ ...filters, target_type: e.target.value })}>
            <option value="">All</option>
            <option value="admin_user">admin_user</option>
            <option value="game">game</option>
            <option value="registration_key">registration_key</option>
            <option value="server">server</option>
          </select>
        </label>
        <label>
          Target ID
          <input value={filters.target_id} onChange={(e) => setFilters({ ...filters, target_id: e.target.value })} />
        </label>
        <label>
          From
          <input type="datetime-local" value={filters.from} onChange={(e) => setFilters({ ...filters, from: e.target.value })} />
        </label>
        <label>
          To
          <input type="datetime-local" value={filters.to} onChange={(e) => setFilters({ ...filters, to: e.target.value })} />
        </label>
        <button type="submit" className="btn btn-primary">
          Filter
        </button>
        <button type="button" className="btn" onClick={reset}>
          Clear filters
        </button>
      </form>

      <ErrorMessage message={error} />

      <CardList empty={items.length === 0} loading={loading} emptyText="No records">
        {items.map((log) => (
          <ExpandableCard
            key={log.id}
            name={`record ${log.id}`}
            title={<span className="mono">{log.action}</span>}
            facts={[
              ['Actor', log.actor_name || '—'],
              ['Target', <span className="mono">{log.target_id || '—'}</span>],
              ['Time', formatTime(log.created_at)],
            ]}
            actions={
              <button type="button" className="btn btn-small" aria-label={`View record ${log.id}`} onClick={() => setSelected(log)}>
                View
              </button>
            }
          />
        ))}
      </CardList>
      <Pagination page={page} pageSize={pageSize} total={total} onChange={setPage} />
      {selected && <LogDialog log={selected} onClose={() => setSelected(null)} />}
    </div>
  )
}

function LogDialog({ log, onClose }: { log: AuditLog; onClose: () => void }) {
  const diff = formatDiff(log.diff)
  return (
    <Modal title={`Audit record · ${log.action}`} onClose={onClose} wide>
      <Details items={[
        ['ID', log.id],
        ['Time', formatTime(log.created_at)],
        ['Actor', log.actor_name || '—'],
        ['Actor type', log.actor_type],
        ['Admin ID', <span className="mono">{log.admin_id ?? '—'}</span>],
        ['Target type', log.target_type],
        ['Target ID', <span className="mono">{log.target_id || '—'}</span>],
        ['IP address', log.ip_address || '—'],
      ]} />
      <h3>Changes</h3>
      {diff ? <pre className="diff" tabIndex={0} aria-label="Changes">{diff}</pre> : <p className="muted">No changes recorded.</p>}
    </Modal>
  )
}
