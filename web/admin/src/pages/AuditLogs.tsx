import { useEffect, useState, type FormEvent } from 'react'
import { api, errorMessage } from '../api/client'
import type { AuditLog } from '../api/types'
import { ErrorMessage, Pagination, formatTime } from '../components/Feedback'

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
          Loại tác nhân
          <select value={filters.actor_type} onChange={(e) => setFilters({ ...filters, actor_type: e.target.value })}>
            <option value="">Tất cả</option>
            <option value="admin">admin</option>
            <option value="game_server">game_server</option>
            <option value="system">system</option>
          </select>
        </label>
        <label>
          Hành động
          <select value={filters.action} onChange={(e) => setFilters({ ...filters, action: e.target.value })}>
            <option value="">Tất cả</option>
            {actions.map((a) => (
              <option key={a} value={a}>
                {a}
              </option>
            ))}
          </select>
        </label>
        <label>
          Loại đối tượng
          <select value={filters.target_type} onChange={(e) => setFilters({ ...filters, target_type: e.target.value })}>
            <option value="">Tất cả</option>
            <option value="admin_user">admin_user</option>
            <option value="game">game</option>
            <option value="registration_key">registration_key</option>
            <option value="server">server</option>
          </select>
        </label>
        <label>
          ID đối tượng
          <input value={filters.target_id} onChange={(e) => setFilters({ ...filters, target_id: e.target.value })} />
        </label>
        <label>
          Từ
          <input type="datetime-local" value={filters.from} onChange={(e) => setFilters({ ...filters, from: e.target.value })} />
        </label>
        <label>
          Đến
          <input type="datetime-local" value={filters.to} onChange={(e) => setFilters({ ...filters, to: e.target.value })} />
        </label>
        <button type="submit" className="btn btn-primary">
          Lọc
        </button>
        <button type="button" className="btn" onClick={reset}>
          Xóa lọc
        </button>
      </form>

      <ErrorMessage message={error} />

      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>ID</th>
              <th>Thời gian</th>
              <th>Tác nhân</th>
              <th>Hành động</th>
              <th>Đối tượng</th>
              <th>IP</th>
              <th>Thay đổi</th>
            </tr>
          </thead>
          <tbody>
            {items.length === 0 && (
              <tr>
                <td colSpan={7} className="empty">
                  {loading ? 'Đang tải…' : 'Không có bản ghi'}
                </td>
              </tr>
            )}
            {items.map((log) => {
              const diff = formatDiff(log.diff)
              return (
                <tr key={log.id}>
                  <td>{log.id}</td>
                  <td>{formatTime(log.created_at)}</td>
                  <td>
                    {log.actor_name || '—'}
                    <div className="muted small">{log.actor_type}</div>
                  </td>
                  <td className="mono">{log.action}</td>
                  <td>
                    <span className="muted small">{log.target_type}</span>
                    <div className="mono">{log.target_id || '—'}</div>
                  </td>
                  <td>{log.ip_address || '—'}</td>
                  <td>
                    {diff ? (
                      <details>
                        <summary>Xem</summary>
                        <pre className="diff">{diff}</pre>
                      </details>
                    ) : (
                      <span className="muted">—</span>
                    )}
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
      <Pagination page={page} pageSize={pageSize} total={total} onChange={setPage} />
    </div>
  )
}
