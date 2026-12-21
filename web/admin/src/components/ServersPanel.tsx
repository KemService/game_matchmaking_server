import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, errorMessage } from '../api/client'
import type { Game, GameServer, HealthResult, ServerStatus } from '../api/types'
import { ConfirmDialog, ErrorMessage, Modal, Pagination, StatusBadge, SuccessMessage, formatTime } from './Feedback'

const PAGE_SIZE = 20

const statusOptions: ServerStatus[] = ['enabled', 'draining', 'disabled', 'pending', 'offline']

function allowedNextStatuses(current: ServerStatus): ('enabled' | 'draining' | 'disabled')[] {
  switch (current) {
    case 'enabled':
    case 'draining':
    case 'disabled':
      return (['enabled', 'draining', 'disabled'] as const).filter((s) => s !== current)
    case 'offline':
      return ['enabled']
    default:
      return []
  }
}

function HealthCell({ health }: { health: HealthResult | null }) {
  if (!health) return <span className="muted">Chưa kiểm tra</span>
  return (
    <div className="health">
      <span className={health.ok ? 'text-ok' : 'text-error'}>{health.ok ? 'OK' : 'Lỗi'}</span>
      {health.status && <span> · {health.status}</span>}
      <div className="muted small">
        {health.ok ? `Phòng ${health.current_rooms}/${health.max_rooms} · ` : ''}
        {health.latency_ms} ms
        {health.ok && health.cpu_percent !== null && health.cpu_percent !== undefined ? ` · CPU ${health.cpu_percent}%` : ''}
      </div>
      {health.error && <div className="text-error small">{health.error}</div>}
      <div className="muted small">{formatTime(health.checked_at)}</div>
    </div>
  )
}

interface ServerFormState {
  server_id: string
  game_id: string
  region: string
  client_host: string
  client_port: string
  control_url: string
  max_rooms: string
  status: 'enabled' | 'disabled'
  metadata: string
}

function ServerForm({
  server,
  fixedGameID,
  onSaved,
  onCancel,
}: {
  server: GameServer | null
  fixedGameID?: string
  onSaved: () => void
  onCancel: () => void
}) {
  const editing = server !== null
  const [form, setForm] = useState<ServerFormState>({
    server_id: server?.server_id ?? '',
    game_id: server?.game_id ?? fixedGameID ?? '',
    region: server?.region ?? '',
    client_host: server?.client_host ?? '',
    client_port: server ? String(server.client_port) : '7777',
    control_url: server?.control_url ?? '',
    max_rooms: server ? String(server.max_rooms) : '50',
    status: server?.status === 'disabled' ? 'disabled' : 'enabled',
    metadata: JSON.stringify(server?.metadata ?? {}, null, 2),
  })
  const [games, setGames] = useState<Game[]>([])
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (editing || fixedGameID) return
    api
      .listGames({ page: 1, page_size: 100 })
      .then((page) => setGames(page.items ?? []))
      .catch((err) => setError(errorMessage(err)))
  }, [editing, fixedGameID])

  function set<K extends keyof ServerFormState>(key: K, value: ServerFormState[K]) {
    setForm((current) => ({ ...current, [key]: value }))
  }

  async function submit(event: FormEvent) {
    event.preventDefault()
    setError('')
    const port = Number(form.client_port)
    const maxRooms = Number(form.max_rooms)
    if (!Number.isInteger(port)) return setError('client_port phải là số nguyên')
    if (!Number.isInteger(maxRooms)) return setError('max_rooms phải là số nguyên')

    let metadata: Record<string, unknown>
    try {
      const parsed: unknown = JSON.parse(form.metadata.trim() || '{}')
      if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) {
        return setError('metadata phải là một JSON object')
      }
      metadata = parsed as Record<string, unknown>
    } catch {
      return setError('metadata không phải JSON hợp lệ')
    }

    setBusy(true)
    try {
      const region = form.region.trim()
      if (server) {
        await api.patchServer(server.server_id, {
          ...(region ? { region } : {}),
          client_host: form.client_host.trim(),
          client_port: port,
          control_url: form.control_url.trim(),
          max_rooms: maxRooms,
          metadata,
        })
      } else {
        await api.createServer({
          server_id: form.server_id.trim(),
          game_id: form.game_id.trim(),
          ...(region ? { region } : {}),
          client_host: form.client_host.trim(),
          client_port: port,
          control_url: form.control_url.trim(),
          max_rooms: maxRooms,
          status: form.status,
          metadata,
        })
      }
      onSaved()
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="form" onSubmit={submit} noValidate>
      <div className="grid-2">
        <label>
          Server ID
          <input value={form.server_id} onChange={(e) => set('server_id', e.target.value)} disabled={editing} />
        </label>
        <label>
          Game ID
          {editing || fixedGameID ? (
            <input value={form.game_id} disabled />
          ) : (
            <input list="server-game-options" value={form.game_id} onChange={(e) => set('game_id', e.target.value)} />
          )}
          <datalist id="server-game-options">
            {games.map((g) => (
              <option key={g.game_id} value={g.game_id}>
                {g.name}
              </option>
            ))}
          </datalist>
        </label>
        <label>
          Region
          <input value={form.region} onChange={(e) => set('region', e.target.value)} placeholder="Để trống để dùng region mặc định" />
        </label>
        <label>
          Client host
          <input value={form.client_host} onChange={(e) => set('client_host', e.target.value)} />
        </label>
        <label>
          Client port
          <input type="number" step="1" value={form.client_port} onChange={(e) => set('client_port', e.target.value)} />
        </label>
        <label>
          Control URL
          <input value={form.control_url} onChange={(e) => set('control_url', e.target.value)} placeholder="http://host:9000" />
        </label>
        <label>
          Số phòng tối đa
          <input type="number" step="1" value={form.max_rooms} onChange={(e) => set('max_rooms', e.target.value)} />
        </label>
        {!editing && (
          <label>
            Trạng thái
            <select value={form.status} onChange={(e) => set('status', e.target.value as 'enabled' | 'disabled')}>
              <option value="enabled">Đang bật</option>
              <option value="disabled">Đã tắt</option>
            </select>
          </label>
        )}
      </div>
      <label>
        Metadata (JSON object)
        <textarea rows={4} value={form.metadata} onChange={(e) => set('metadata', e.target.value)} />
      </label>
      <ErrorMessage message={error} />
      <div className="actions actions-end">
        <button type="button" className="btn" onClick={onCancel} disabled={busy}>
          Hủy
        </button>
        <button type="submit" className="btn btn-primary" disabled={busy}>
          {busy ? 'Đang lưu…' : 'Lưu'}
        </button>
      </div>
    </form>
  )
}

type Pending =
  | { kind: 'delete'; server: GameServer }
  | { kind: 'approve'; server: GameServer }
  | { kind: 'status'; server: GameServer; status: 'enabled' | 'draining' | 'disabled' }

export function ServersPanel({ fixedGameID, showGameFilter = true }: { fixedGameID?: string; showGameFilter?: boolean }) {
  const [filters, setFilters] = useState({ game_id: fixedGameID ?? '', region: '', status: '', source: '' })
  const [applied, setApplied] = useState(filters)
  const [page, setPage] = useState(1)
  const [data, setData] = useState<{ items: GameServer[]; total: number; page_size: number }>({
    items: [],
    total: 0,
    page_size: PAGE_SIZE,
  })
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [formServer, setFormServer] = useState<GameServer | null | undefined>(undefined)
  const [pending, setPending] = useState<Pending | null>(null)
  const [pendingBusy, setPendingBusy] = useState(false)
  const [pendingError, setPendingError] = useState('')
  const [pinging, setPinging] = useState<string | null>(null)
  const [reloadKey, setReloadKey] = useState(0)

  const reload = useCallback(() => setReloadKey((k) => k + 1), [])

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    api
      .listServers({
        game_id: fixedGameID ?? applied.game_id.trim(),
        region: applied.region.trim(),
        status: applied.status,
        source: applied.source,
        page,
        page_size: PAGE_SIZE,
      })
      .then((result) => {
        if (cancelled) return
        setData({ items: result.items ?? [], total: result.total, page_size: result.page_size || PAGE_SIZE })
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
  }, [applied, page, fixedGameID, reloadKey])

  function applyFilters(event: FormEvent) {
    event.preventDefault()
    setPage(1)
    setApplied(filters)
  }

  async function ping(server: GameServer) {
    setPinging(server.server_id)
    setError('')
    setNotice('')
    try {
      const result = await api.pingServer(server.server_id)
      setNotice(
        result.health.ok
          ? `Ping ${server.server_id}: thành công, trạng thái health "${result.health.status}", ${result.health.latency_ms} ms.`
          : `Ping ${server.server_id}: thất bại. ${result.health.error ?? ''}`.trim(),
      )
      reload()
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setPinging(null)
    }
  }

  async function runPending() {
    if (!pending) return
    setPendingBusy(true)
    setPendingError('')
    try {
      if (pending.kind === 'delete') await api.deleteServer(pending.server.server_id)
      else if (pending.kind === 'approve') await api.approveServer(pending.server.server_id)
      else await api.patchServer(pending.server.server_id, { status: pending.status })
      setPending(null)
      reload()
    } catch (err) {
      setPendingError(errorMessage(err))
    } finally {
      setPendingBusy(false)
    }
  }

  function openStatus(server: GameServer, status: string) {
    if (status === 'enabled' || status === 'draining' || status === 'disabled') {
      setPendingError('')
      setPending({ kind: 'status', server, status })
    }
  }

  return (
    <section>
      <form className="filters" onSubmit={applyFilters}>
        {showGameFilter && !fixedGameID && (
          <label>
            Game ID
            <input value={filters.game_id} onChange={(e) => setFilters({ ...filters, game_id: e.target.value })} />
          </label>
        )}
        <label>
          Region
          <input value={filters.region} onChange={(e) => setFilters({ ...filters, region: e.target.value })} />
        </label>
        <label>
          Trạng thái
          <select value={filters.status} onChange={(e) => setFilters({ ...filters, status: e.target.value })}>
            <option value="">Tất cả</option>
            {statusOptions.map((s) => (
              <option key={s} value={s}>
                {s}
              </option>
            ))}
          </select>
        </label>
        <label>
          Nguồn
          <select value={filters.source} onChange={(e) => setFilters({ ...filters, source: e.target.value })}>
            <option value="">Tất cả</option>
            <option value="manual">manual</option>
            <option value="auto">auto</option>
          </select>
        </label>
        <button type="submit" className="btn">
          Lọc
        </button>
        <button type="button" className="btn btn-primary" onClick={() => setFormServer(null)}>
          + Thêm máy chủ thủ công
        </button>
      </form>

      <ErrorMessage message={error} />
      {notice && (notice.includes('thất bại') ? <ErrorMessage message={notice} /> : <SuccessMessage message={notice} />)}

      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Server ID</th>
              <th>Game</th>
              <th>Region</th>
              <th>Nguồn</th>
              <th>Địa chỉ client</th>
              <th>Control URL</th>
              <th>Trạng thái</th>
              <th>Cooldown</th>
              <th>Health gần nhất</th>
              <th>Thao tác</th>
            </tr>
          </thead>
          <tbody>
            {data.items.length === 0 && (
              <tr>
                <td colSpan={10} className="empty">
                  {loading ? 'Đang tải…' : 'Không có máy chủ nào'}
                </td>
              </tr>
            )}
            {data.items.map((server) => {
              const next = allowedNextStatuses(server.status)
              return (
                <tr key={server.server_id}>
                  <td>
                    <strong>{server.server_id}</strong>
                    <div className="muted small">Tối đa {server.max_rooms} phòng</div>
                  </td>
                  <td>{server.game_id}</td>
                  <td>{server.region}</td>
                  <td>
                    <StatusBadge status={server.source} />
                  </td>
                  <td>
                    {server.client_host}:{server.client_port}
                  </td>
                  <td className="mono small">{server.control_url}</td>
                  <td>
                    <StatusBadge status={server.status} />
                  </td>
                  <td>
                    {server.in_cooldown ? (
                      <div>
                        <span className="badge badge-cooldown">Cooldown</span>
                        <div className="muted small">Đến {formatTime(server.cooldown_until)}</div>
                      </div>
                    ) : (
                      <span className="muted">—</span>
                    )}
                    {server.consecutive_failures > 0 && (
                      <div className="muted small">Lỗi liên tiếp: {server.consecutive_failures}</div>
                    )}
                  </td>
                  <td>
                    <HealthCell health={server.last_health} />
                  </td>
                  <td>
                    <div className="row-actions">
                      <button type="button" className="btn btn-small" onClick={() => setFormServer(server)}>
                        Sửa
                      </button>
                      {server.status === 'pending' && (
                        <button
                          type="button"
                          className="btn btn-small btn-primary"
                          onClick={() => {
                            setPendingError('')
                            setPending({ kind: 'approve', server })
                          }}
                        >
                          Duyệt
                        </button>
                      )}
                      {next.length > 0 && (
                        <select
                          className="select-small"
                          value=""
                          aria-label={`Đổi trạng thái ${server.server_id}`}
                          onChange={(e) => openStatus(server, e.target.value)}
                        >
                          <option value="">Đổi trạng thái…</option>
                          {next.map((s) => (
                            <option key={s} value={s}>
                              {s}
                            </option>
                          ))}
                        </select>
                      )}
                      <button
                        type="button"
                        className="btn btn-small"
                        disabled={pinging === server.server_id}
                        onClick={() => ping(server)}
                      >
                        {pinging === server.server_id ? 'Đang ping…' : 'Ping'}
                      </button>
                      <button
                        type="button"
                        className="btn btn-small btn-danger-outline"
                        onClick={() => {
                          setPendingError('')
                          setPending({ kind: 'delete', server })
                        }}
                      >
                        Xóa
                      </button>
                    </div>
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
      <Pagination page={page} pageSize={data.page_size} total={data.total} onChange={setPage} />

      {formServer !== undefined && (
        <Modal title={formServer ? `Sửa máy chủ ${formServer.server_id}` : 'Thêm máy chủ thủ công'} onClose={() => setFormServer(undefined)} wide>
          <ServerForm
            server={formServer}
            fixedGameID={fixedGameID}
            onCancel={() => setFormServer(undefined)}
            onSaved={() => {
              setFormServer(undefined)
              reload()
            }}
          />
        </Modal>
      )}

      {pending && (
        <ConfirmDialog
          title={
            pending.kind === 'delete' ? 'Xóa máy chủ' : pending.kind === 'approve' ? 'Duyệt máy chủ' : 'Đổi trạng thái máy chủ'
          }
          message={
            pending.kind === 'delete' ? (
              <>
                Xóa máy chủ <strong>{pending.server.server_id}</strong>?
              </>
            ) : pending.kind === 'approve' ? (
              <>
                Duyệt máy chủ <strong>{pending.server.server_id}</strong> sang trạng thái enabled?
              </>
            ) : (
              <>
                Chuyển <strong>{pending.server.server_id}</strong> từ {pending.server.status} sang {pending.status}?
              </>
            )
          }
          confirmLabel={pending.kind === 'delete' ? 'Xóa' : 'Xác nhận'}
          danger={pending.kind === 'delete'}
          busy={pendingBusy}
          error={pendingError}
          onConfirm={runPending}
          onCancel={() => setPending(null)}
        />
      )}
    </section>
  )
}
