import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, errorMessage } from '../api/client'
import type { Game, GameInput } from '../api/types'
import { ConfirmDialog, ErrorMessage, Modal, Pagination, StatusBadge, formatTime } from '../components/Feedback'
import { GameForm, defaultMode } from '../components/GameForm'
import { useCanWrite } from '../auth'
import { Link, navigate } from '../router'

const PAGE_SIZE = 20

export function Games() {
  const canWrite = useCanWrite()
  const [filters, setFilters] = useState({ q: '', status: '' })
  const [applied, setApplied] = useState(filters)
  const [page, setPage] = useState(1)
  const [items, setItems] = useState<Game[]>([])
  const [total, setTotal] = useState(0)
  const [pageSize, setPageSize] = useState(PAGE_SIZE)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [reloadKey, setReloadKey] = useState(0)
  const [creating, setCreating] = useState(false)
  const [createBusy, setCreateBusy] = useState(false)
  const [createError, setCreateError] = useState('')
  const [deleting, setDeleting] = useState<Game | null>(null)
  const [deleteBusy, setDeleteBusy] = useState(false)
  const [deleteError, setDeleteError] = useState('')
  const [toggling, setToggling] = useState<string | null>(null)

  const reload = useCallback(() => setReloadKey((k) => k + 1), [])

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    api
      .listGames({ q: applied.q.trim(), status: applied.status, page, page_size: PAGE_SIZE })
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
  }, [applied, page, reloadKey])

  function applyFilters(event: FormEvent) {
    event.preventDefault()
    setPage(1)
    setApplied(filters)
  }

  async function create(body: GameInput) {
    setCreateBusy(true)
    setCreateError('')
    try {
      const game = await api.createGame(body)
      setCreating(false)
      navigate(`/games/${encodeURIComponent(game.game_id)}`)
    } catch (err) {
      setCreateError(errorMessage(err))
    } finally {
      setCreateBusy(false)
    }
  }

  async function toggle(game: Game) {
    setToggling(game.game_id)
    setError('')
    try {
      await api.updateGame(game.game_id, {
        game_code: game.game_code,
        name: game.name,
        description: game.description,
        status: game.status === 'enabled' ? 'disabled' : 'enabled',
        modes: game.modes,
        solo_match_disabled: game.solo_match_disabled,
        custom_match_enabled: game.custom_match_enabled,
        custom_match_modes: game.custom_match_modes,
        team_match_modes: game.team_match_modes,
      })
      reload()
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setToggling(null)
    }
  }

  async function remove() {
    if (!deleting) return
    setDeleteBusy(true)
    setDeleteError('')
    try {
      await api.deleteGame(deleting.game_id)
      setDeleting(null)
      reload()
    } catch (err) {
      setDeleteError(errorMessage(err))
    } finally {
      setDeleteBusy(false)
    }
  }

  return (
    <div>
      <div className="page-header">
        <h1>Danh sách game</h1>
      </div>
      <form className="filters" onSubmit={applyFilters}>
        <label>
          Tìm kiếm
          <input
            value={filters.q}
            onChange={(e) => setFilters({ ...filters, q: e.target.value })}
            placeholder="game_id hoặc tên"
          />
        </label>
        <label>
          Trạng thái
          <select value={filters.status} onChange={(e) => setFilters({ ...filters, status: e.target.value })}>
            <option value="">Tất cả</option>
            <option value="enabled">enabled</option>
            <option value="disabled">disabled</option>
          </select>
        </label>
        <button type="submit" className="btn">
          Lọc
        </button>
        {canWrite && (
          <button
            type="button"
            className="btn btn-primary"
            onClick={() => {
              setCreateError('')
              setCreating(true)
            }}
          >
            + Tạo game
          </button>
        )}
      </form>

      <ErrorMessage message={error} />

      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Game ID</th>
              <th>Game code</th>
              <th>Tên</th>
              <th>Trạng thái</th>
              <th>Số mode</th>
              <th>Cập nhật</th>
              <th>Thao tác</th>
            </tr>
          </thead>
          <tbody>
            {items.length === 0 && (
              <tr>
                <td colSpan={7} className="empty">
                  {loading ? 'Đang tải…' : 'Chưa có game nào'}
                </td>
              </tr>
            )}
            {items.map((game) => {
              const detail = `/games/${encodeURIComponent(game.game_id)}`
              return (
                <tr key={game.game_id}>
                  <td>
                    <Link to={detail} className="mono">
                      {game.game_id}
                    </Link>
                  </td>
                  <td>{game.game_code}</td>
                  <td>{game.name}</td>
                  <td>
                    <StatusBadge status={game.status} />
                  </td>
                  <td>{game.modes?.length ?? 0}</td>
                  <td>{formatTime(game.updated_at)}</td>
                  <td>
                    <div className="row-actions">
                      <Link to={detail} className="btn btn-small">
                        {canWrite ? 'Sửa' : 'Xem'}
                      </Link>
                      {canWrite && (
                        <>
                          <button
                            type="button"
                            className="btn btn-small"
                            disabled={toggling === game.game_id}
                            onClick={() => toggle(game)}
                          >
                            {game.status === 'enabled' ? 'Tắt' : 'Bật'}
                          </button>
                          <button
                            type="button"
                            className="btn btn-small btn-danger-outline"
                            onClick={() => {
                              setDeleteError('')
                              setDeleting(game)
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
      <Pagination page={page} pageSize={pageSize} total={total} onChange={setPage} />

      {creating && (
        <Modal title="Tạo game" onClose={() => setCreating(false)} wide>
          <GameForm
            creating
            initial={{ game_id: '', game_code: '', name: '', description: '', status: 'enabled', modes: [defaultMode()] }}
            busy={createBusy}
            apiError={createError}
            submitLabel="Tạo game"
            onSubmit={create}
            onCancel={() => setCreating(false)}
          />
        </Modal>
      )}

      {deleting && (
        <ConfirmDialog
          title="Xóa game"
          message={
            <>
              Xóa game <strong>{deleting.game_id}</strong>? Registration Key và máy chủ của game cũng sẽ bị xóa.
            </>
          }
          confirmLabel="Xóa"
          danger
          busy={deleteBusy}
          error={deleteError}
          onConfirm={remove}
          onCancel={() => setDeleting(null)}
        />
      )}
    </div>
  )
}
