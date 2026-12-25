import { useEffect, useState } from 'react'
import { api, errorMessage } from '../api/client'
import type { Overview as OverviewData } from '../api/types'
import { ErrorMessage, StatusBadge, formatDurationSince, formatTime } from '../components/Feedback'
import { Link, navigate } from '../router'

const REFRESH_MS = 5000
const statuses = ['online', 'offline']

export function Overview() {
  const [data, setData] = useState<OverviewData | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let stopped = false
    const controller = new AbortController()

    async function load() {
      try {
        const result = await api.overview(controller.signal)
        if (!stopped) {
          setData(result)
          setError('')
        }
      } catch (err) {
        if (stopped || (err instanceof DOMException && err.name === 'AbortError')) return
        setError(errorMessage(err))
      }
    }

    void load()
    const timer = window.setInterval(() => void load(), REFRESH_MS)
    return () => {
      stopped = true
      controller.abort()
      window.clearInterval(timer)
    }
  }, [])

  return (
    <div>
      <div className="page-header">
        <h1>Tổng quan</h1>
        {data && <span className="muted">Cập nhật lúc {formatTime(data.generated_at)} · tự làm mới mỗi 5 giây</span>}
      </div>
      <ErrorMessage message={error} />
      {!data ? (
        !error && <p className="muted">Đang tải…</p>
      ) : (
        <>
          <div className="stats">
            <div className="stat">
              <span className="stat-label">Người đang chờ</span>
              <span className="stat-value">{data.queued_players_total}</span>
            </div>
            <div className="stat">
              <span className="stat-label">Trận đã tạo</span>
              <span className="stat-value">{data.matches_created_total}</span>
            </div>
            <div className="stat">
              <span className="stat-label">Máy chủ</span>
              <span className="stat-value">{data.servers.total}</span>
            </div>
            <div className="stat">
              <span className="stat-label">Máy chủ cooldown</span>
              <span className="stat-value">{data.servers.in_cooldown}</span>
            </div>
            <div className="stat">
              <span className="stat-label">Máy chủ unresponsive</span>
              <span className="stat-value">{data.servers.in_unresponsive}</span>
            </div>
            <div className="stat">
              <span className="stat-label">Game</span>
              <span className="stat-value">{data.games.total}</span>
              <span className="muted small">
                {data.games.enabled} bật · {data.games.disabled} tắt
              </span>
            </div>
          </div>

          <section className="card">
            <h2>Máy chủ theo trạng thái</h2>
            <div className="status-counts">
              {statuses.map((status) => (
                <div key={status} className="status-count">
                  <StatusBadge status={status} />
                  <strong>{data.servers.by_status?.[status] ?? 0}</strong>
                </div>
              ))}
            </div>
          </section>

          <section className="card">
            <h2>Người đang chờ theo game / mode / region</h2>
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Game</th>
                    <th>Mode</th>
                    <th>Region</th>
                    <th>Số người chờ</th>
                    <th>Chờ lâu nhất (giây)</th>
                  </tr>
                </thead>
                <tbody>
                  {data.queues.length === 0 && (
                    <tr>
                      <td colSpan={5} className="empty">
                        Không có người chơi đang chờ
                      </td>
                    </tr>
                  )}
                  {data.queues.map((q) => (
                    <tr key={`${q.game_id}|${q.mode}|${q.region}`}>
                      <td>
                        <Link to={`/games/${encodeURIComponent(q.game_id)}`}>{q.game_id}</Link>
                      </td>
                      <td>{q.mode}</td>
                      <td>{q.region}</td>
                      <td>{q.queued_players}</td>
                      <td>{q.oldest_wait_sec}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>

          <section className="card">
            <h2>Máy chủ đang cooldown</h2>
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Server ID</th>
                    <th>Game</th>
                    <th>Cooldown đến</th>
                  </tr>
                </thead>
                <tbody>
                  {data.cooldown_servers.length === 0 && (
                    <tr>
                      <td colSpan={3} className="empty">
                        Không có máy chủ đang cooldown
                      </td>
                    </tr>
                  )}
                  {data.cooldown_servers.map((s) => (
                    <tr key={s.server_id}>
                      <td>{s.server_id}</td>
                      <td>{s.game_id}</td>
                      <td>{formatTime(s.cooldown_until)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>

          <section className="card">
            <div className="page-header">
              <h2>Máy chủ đang Unresponsive</h2>
              {data.servers.in_unresponsive > 0 && (
                <Link to="/servers?unresponsive=true" className="btn">
                  Xem tất cả trên trang Máy chủ
                </Link>
              )}
            </div>
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Server ID</th>
                    <th>Game</th>
                    <th>Trạng thái</th>
                    <th>Thời lượng unresponsive</th>
                    <th>Từ lúc</th>
                    <th>Thao tác</th>
                  </tr>
                </thead>
                <tbody>
                  {data.unresponsive_servers.length === 0 && (
                    <tr>
                      <td colSpan={6} className="empty">
                        Không có máy chủ đang unresponsive
                      </td>
                    </tr>
                  )}
                  {data.unresponsive_servers.map((s) => (
                    <tr key={s.server_id}>
                      <td>{s.server_id}</td>
                      <td>{s.game_id}</td>
                      <td>
                        <StatusBadge status={s.is_online ? 'online' : 'offline'} />
                      </td>
                      <td>{formatDurationSince(s.unresponsive_since)}</td>
                      <td>{formatTime(s.unresponsive_since)}</td>
                      <td>
                        <button
                          type="button"
                          className="btn btn-small btn-primary"
                          onClick={() =>
                            navigate(`/servers?unresponsive=true&server_id=${encodeURIComponent(s.server_id)}`)
                          }
                        >
                          Quản lý
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>
        </>
      )}
    </div>
  )
}
