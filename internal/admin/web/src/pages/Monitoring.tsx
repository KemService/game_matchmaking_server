import { useEffect, useRef, useState } from 'react'
import { api, errorMessage } from '../api/client'
import type { GameServer } from '../api/types'
import { usePingCooldown } from '../pingCooldown'
import { ErrorMessage, formatDurationSince, formatTime, Pagination } from '../components/Feedback'

import { capacity, initialMonitoringRows, monitoringStats } from './monitoringState'

const pageSize = 20
const defaults = { game_id: '', region: '', status: '' }

export function Monitoring() {
  const cooldown = usePingCooldown()
  const [filters, setFilters] = useState(defaults)
  const [query, setQuery] = useState({ ...defaults, page: 1 })
  const [rows, setRows] = useState<GameServer[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(new Set<string>())
  const generation = useRef(0)
  const eligible = rows.filter(row => !busy.has(row.server_id))
  const wait = cooldown.remaining

  useEffect(() => {
    let active = true
    setRows([])
    setTotal(0)
    setError('')
    setLoading(true)
    api.listServers({ ...query, page_size: pageSize })
      .then(result => {
        if (!active) return
        setRows(initialMonitoringRows(result.items))
        setTotal(result.total)
      })
      .catch(err => { if (active) setError(errorMessage(err)) })
      .finally(() => { if (active) setLoading(false) })
    return () => { active = false; generation.current++ }
  }, [query])

  async function ping(targets: GameServer[]) {
    const view = generation.current
    const ids = targets.map(row => row.server_id).filter(id => !busy.has(id))
    if (!ids.length || !cooldown.start()) return
    setBusy(prev => new Set([...prev, ...ids]))
    setError('')
    try {
      const result = await api.monitorServers(ids)
      if (view !== generation.current) return
      const updates = new Map(result.servers.map(s => [s.server_id, s]))
      setRows(prev => prev.map(row => ({ ...row, ...updates.get(row.server_id) })))
    } catch (err) {
      cooldown.syncError(err)
      if (view === generation.current) setError('Không nhận được kết quả Ping. ' + errorMessage(err))
    } finally {
      setBusy(prev => new Set([...prev].filter(id => !ids.includes(id))))
    }
  }

  const stats = monitoringStats(rows)

  return <div>
    <div className="page-header">
      <h1>Giám sát máy chủ</h1>
      <button className="btn btn-primary" disabled={!eligible.length || wait > 0} onClick={() => ping(rows)}>
        Ping All ({eligible.length}){wait > 0 ? ` · Chờ ${wait}s` : ''}
      </button>
    </div>
    <div className="stats">{stats.map(([label, value]) => <div className="stat" key={label}>
      <div className="stat-label">{label}</div><div className="stat-value">{loading ? '—' : value}</div>
    </div>)}</div>
    <section className="card">
      <form className="filters" onSubmit={e => {
        e.preventDefault()
        setQuery({ game_id: filters.game_id.trim(), region: filters.region.trim(), status: filters.status, page: 1 })
      }}>
        <label>Game ID<input value={filters.game_id} onChange={e => setFilters({ ...filters, game_id: e.target.value })} /></label>
        <label>Khu vực<input value={filters.region} onChange={e => setFilters({ ...filters, region: e.target.value })} /></label>
        <label>Trạng thái phân trận<select value={filters.status} onChange={e => setFilters({ ...filters, status: e.target.value })}>
          <option value="">Tất cả</option>
          {['online', 'offline'].map(s => <option key={s}>{s}</option>)}
        </select></label>
        <button className="btn btn-primary">Lọc</button>
        <button type="button" className="btn" onClick={() => { setFilters(defaults); setQuery({ ...defaults, page: 1 }) }}>Đặt lại</button>
      </form>
      <p className="muted small">Bấm Ping hoặc Ping All để kiểm tra. Kết quả chỉ hiển thị trong lần xem này. Tổng người chơi và trận chỉ tính các máy chủ kết nối được trên trang này.</p>
      <ErrorMessage message={error} />
      <div className="table-wrap"><table>
        <thead><tr>{['Máy chủ','Game / Khu vực','Kết nối','Trận','Người chơi','Bot','Độ trễ','Thao tác'].map(h => <th key={h}>{h}</th>)}</tr></thead>
        <tbody>
          {!rows.length && <tr><td colSpan={8}>{loading ? 'Đang tải…' : 'Không có máy chủ'}</td></tr>}
          {rows.map(row => {
            const { server_id: id, last_health: h } = row
            const m = h?.ok ? h.metrics : undefined
            return <tr key={id}>
              <td>
                <strong>{id}</strong>
                <div className="muted small">{row.is_online ? "online" : "offline"}{row.unresponsive && " · Không phản hồi"}</div>
                {row.unresponsive && <div className="muted small">Thời lượng unresponsive: {formatDurationSince(row.unresponsive_since)}</div>}
              </td>
              <td>{row.game_id}<div className="muted small">{row.region}</div></td>
              <td>
                <span className={!h ? 'muted' : h.ok ? 'text-ok' : 'text-error'}>
                  {!h ? 'Chưa kiểm tra' : h.ok ? m?.status : 'Mất kết nối'}
                </span>
                {h && <div className="muted small">{formatTime(h.checked_at)}</div>}
              </td>
              <td>{capacity(m?.active_matches, m?.max_matches)}</td>
              <td>{capacity(m?.player_count, m?.max_players)}</td>
              <td>{capacity(m?.bot_count, m?.max_bots)}</td>
              <td>{h?.ok ? h.latency_ms + ' ms' : '—'}</td>
              <td><button className="btn btn-small" disabled={busy.has(id) || wait > 0} onClick={() => ping([row])}>
                {busy.has(id) ? 'Đang ping…' : wait ? `Chờ ${wait}s` : 'Ping'}
              </button></td>
            </tr>
          })}
        </tbody>
      </table></div>
      <Pagination page={query.page} pageSize={pageSize} total={total} onChange={page => setQuery({ ...query, page })} />
    </section>
  </div>
}
