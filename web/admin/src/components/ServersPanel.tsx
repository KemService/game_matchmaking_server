import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, errorMessage } from '../api/client'
import type { Game, GameServer, HealthResult, ServerStatus } from '../api/types'
import { useCanWrite } from '../auth'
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
      <span className={health.ok ? 'text-ok' : 'text-error'}>{health.ok ? 'Còn sống' : 'Lỗi'}</span>
      <div className="muted small">{health.latency_ms} ms</div>
      {health.metrics && (
        <div className="small">
          {health.metrics.status} · {health.metrics.active_matches} trận<br />
          {health.metrics.player_count} người · {health.metrics.bot_count} bot
        </div>
      )}
      {health.error && <div className="text-error small">{health.error}</div>}
      <div className="muted small">{formatTime(health.checked_at)}</div>
    </div>
  )
}

interface ServerFormState {
  game_id: string
  region: string
  health_url: string
  accept_url: string
  status: 'enabled' | 'disabled'
  metadata: string
}

const PICKER_PAGE_SIZE = 10

function GamePicker({ onSelect, onClose }: { onSelect: (game: Game) => void; onClose: () => void }) {
  const [query, setQuery] = useState('')
  const [applied, setApplied] = useState('')
  const [page, setPage] = useState(1)
  const [items, setItems] = useState<Game[]>([])
  const [total, setTotal] = useState(0)
  const [pageSize, setPageSize] = useState(PICKER_PAGE_SIZE)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    api
      .listGames({ q: applied, page, page_size: PICKER_PAGE_SIZE })
      .then((result) => {
        if (cancelled) return
        setItems(result.items ?? [])
        setTotal(result.total)
        setPageSize(result.page_size || PICKER_PAGE_SIZE)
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

  function search(event: FormEvent) {
    event.preventDefault()
    setPage(1)
    setApplied(query.trim())
  }

  return (
    <Modal title="Chọn game" onClose={onClose} wide>
      <form className="filters" onSubmit={search}>
        <label>
          Tìm kiếm
          <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="game_id hoặc tên" autoFocus />
        </label>
        <button type="submit" className="btn">
          Tìm
        </button>
      </form>
      <ErrorMessage message={error} />
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Game ID</th>
              <th>Tên</th>
              <th>Trạng thái</th>
              <th>Thao tác</th>
            </tr>
          </thead>
          <tbody>
            {items.length === 0 && (
              <tr>
                <td colSpan={4} className="empty">
                  {loading ? 'Đang tải…' : 'Không có game nào'}
                </td>
              </tr>
            )}
            {items.map((game) => (
              <tr key={game.game_id} onClick={() => onSelect(game)} style={{ cursor: 'pointer' }}>
                <td className="mono">{game.game_id}</td>
                <td>{game.name}</td>
                <td>
                  <StatusBadge status={game.status} />
                </td>
                <td>
                  <button type="button" className="btn btn-small btn-primary" onClick={() => onSelect(game)}>
                    Chọn
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <Pagination page={page} pageSize={pageSize} total={total} onChange={setPage} />
    </Modal>
  )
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
    game_id: server?.game_id ?? fixedGameID ?? '',
    region: server?.region ?? '',
    health_url: server?.health_url ?? '',
    accept_url: server?.accept_url ?? '',
    status: server?.status === 'disabled' ? 'disabled' : 'enabled',
    metadata: JSON.stringify(server?.metadata ?? {}, null, 2),
  })
  const [gameName, setGameName] = useState('')
  const [picking, setPicking] = useState(false)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const gameLocked = editing || Boolean(fixedGameID)

  useEffect(() => {
    if (!form.game_id) {
      setGameName('')
      return
    }
    let cancelled = false
    api
      .getGame(form.game_id)
      .then((game) => {
        if (!cancelled) setGameName(game.name)
      })
      .catch(() => {
        if (!cancelled) setGameName('')
      })
    return () => {
      cancelled = true
    }
  }, [form.game_id])

  function set<K extends keyof ServerFormState>(key: K, value: ServerFormState[K]) {
    setForm((current) => ({ ...current, [key]: value }))
  }

  async function submit(event: FormEvent) {
    event.preventDefault()
    setError('')
    if (!editing && !form.game_id) {
      setError('Hãy chọn game cho máy chủ')
      return
    }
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
          health_url: form.health_url.trim(),
          accept_url: form.accept_url.trim(),
          metadata,
        })
      } else {
        await api.createServer({
          game_id: form.game_id.trim(),
          ...(region ? { region } : {}),
          health_url: form.health_url.trim(),
          accept_url: form.accept_url.trim(),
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
    <>
    <form className="form" onSubmit={submit} noValidate>
      <div className="grid-2">
        {editing && server && (
          <label>
            Server ID
            <input value={server.server_id} readOnly disabled />
          </label>
        )}
        <div>
          <label>
            Game
            <input
              value={form.game_id ? (gameName ? `${gameName} (${form.game_id})` : form.game_id) : ''}
              placeholder="Chưa chọn game"
              readOnly
              disabled={gameLocked}
            />
          </label>
          {!gameLocked && (
            <div className="actions">
              <button type="button" className="btn btn-small" onClick={() => setPicking(true)}>
                Chọn game
              </button>
            </div>
          )}
        </div>
        <label>
          Region
          <input value={form.region} onChange={(e) => set('region', e.target.value)} placeholder="Để trống để dùng region mặc định" />
        </label>
        <label>
          Health URL
          <input
            value={form.health_url}
            onChange={(e) => set('health_url', e.target.value)}
            placeholder="http://10.0.1.20:9000/internal/health"
          />
        </label>
        <label>
          Accept URL
          <input
            value={form.accept_url}
            onChange={(e) => set('accept_url', e.target.value)}
            placeholder="http://10.0.1.20:9000/internal/rooms/accept"
          />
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
    {picking && (
      <GamePicker
        onClose={() => setPicking(false)}
        onSelect={(game) => {
          set('game_id', game.game_id)
          setGameName(game.name)
          setPicking(false)
        }}
      />
    )}
    </>
  )
}

type Pending =
  | { kind: 'delete'; server: GameServer }
  | { kind: 'approve'; server: GameServer }
  | { kind: 'status'; server: GameServer; status: 'enabled' | 'draining' | 'disabled' }

export function ServersPanel({ fixedGameID, showGameFilter = true }: { fixedGameID?: string; showGameFilter?: boolean }) {
  const canWrite = useCanWrite()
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
          ? `Ping ${server.server_id}: thành công, máy chủ còn sống, ${result.health.latency_ms} ms.`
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
        {canWrite && (
          <button type="button" className="btn btn-primary" onClick={() => setFormServer(null)}>
            + Thêm máy chủ thủ công
          </button>
        )}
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
              <th>Health URL</th>
              <th>Accept URL</th>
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
                  </td>
                  <td>{server.game_id}</td>
                  <td>{server.region}</td>
                  <td>
                    <StatusBadge status={server.source} />
                  </td>
                  <td className="mono small">{server.health_url}</td>
                  <td className="mono small">{server.accept_url}</td>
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
                      {!canWrite && <span className="muted">—</span>}
                      {canWrite && (
                      <button type="button" className="btn btn-small" onClick={() => setFormServer(server)}>
                        Sửa
                      </button>
                      )}
                      {canWrite && server.status === 'pending' && (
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
                      {canWrite && next.length > 0 && (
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
                      {canWrite && (
                        <>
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
                        </>
                      )}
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
