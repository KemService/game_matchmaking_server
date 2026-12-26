import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, errorMessage } from '../api/client'
import type { Game, GameInput, Mode } from '../api/types'
import { ConfirmDialog, ErrorMessage, Modal, Pagination, StatusBadge, formatTime } from '../components/Feedback'
import { CardList, Details, ExpandableCard } from '../components/ExpandableCard'
import { GameForm } from '../components/GameForm'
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
        <h1>Games</h1>
        {canWrite && (
          <button
            type="button"
            className="btn btn-primary"
            onClick={() => {
              setCreateError('')
              setCreating(true)
            }}
          >
            + New game
          </button>
        )}
      </div>
      <form className="filters" onSubmit={applyFilters}>
        <label>
          Search
          <input
            value={filters.q}
            onChange={(e) => setFilters({ ...filters, q: e.target.value })}
            placeholder="game_id or name"
          />
        </label>
        <label>
          Status
          <select value={filters.status} onChange={(e) => setFilters({ ...filters, status: e.target.value })}>
            <option value="">All</option>
            <option value="enabled">enabled</option>
            <option value="disabled">disabled</option>
          </select>
        </label>
        <button type="submit" className="btn">
          Filter
        </button>
      </form>

      <ErrorMessage message={error} />

      <CardList empty={items.length === 0} loading={loading} emptyText="No games yet">
        {items.map((game) => {
          const detail = `/games/${encodeURIComponent(game.game_id)}`
          return (
            <ExpandableCard
              key={game.game_id}
              name={game.name}
              title={<Link to={detail}>{game.name}</Link>}
              badges={<StatusBadge status={game.status} />}
              subtitle={<span className="mono">{game.game_id}</span>}
              facts={[['Game code', game.game_code], ['Solo modes', game.modes?.length ?? 0]]}
              actions={
                <>
                  <Link to={detail} className="btn btn-small">
                    {canWrite ? 'Edit' : 'View'}
                  </Link>
                  {canWrite && (
                    <>
                      <button
                        type="button"
                        className="btn btn-small"
                        disabled={toggling === game.game_id}
                        onClick={() => toggle(game)}
                      >
                        {game.status === 'enabled' ? 'Disable' : 'Enable'}
                      </button>
                      <button
                        type="button"
                        className="btn btn-small btn-danger-outline"
                        onClick={() => {
                          setDeleteError('')
                          setDeleting(game)
                        }}
                      >
                        Delete
                      </button>
                    </>
                  )}
                </>
              }
            >
              <Details items={[
                ['Game ID', <span className="mono">{game.game_id}</span>],
                ['Game code', game.game_code],
                ['Description', game.description || '—'],
                ['Created', formatTime(game.created_at)],
                ['Updated', formatTime(game.updated_at)],
                ['Solo Match modes', <ModeList modes={game.modes} />],
                ['Custom Match modes', <ModeList modes={game.custom_match_modes} />],
                ['Team Match modes', <ModeList modes={game.team_match_modes} />],
              ]} />
            </ExpandableCard>
          )
        })}
      </CardList>
      <Pagination page={page} pageSize={pageSize} total={total} onChange={setPage} />

      {creating && (
        <Modal title="New game" onClose={() => setCreating(false)} wide>
          <GameForm
            creating
            initial={{ game_id: '', game_code: '', name: '', description: '', status: 'enabled', modes: [] }}
            busy={createBusy}
            apiError={createError}
            submitLabel="Create game"
            onSubmit={create}
            onCancel={() => setCreating(false)}
          />
        </Modal>
      )}

      {deleting && (
        <ConfirmDialog
          title="Delete game"
          message={
            <>
              Delete game <strong>{deleting.game_id}</strong>? Its Registration Keys and servers will also be deleted.
            </>
          }
          confirmLabel="Delete"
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

function ModeList({ modes }: { modes?: (Pick<Mode, 'mode_id' | 'display_name' | 'enabled' | 'algorithm'> & Partial<Mode>)[] }) {
  if (!modes?.length) return <>—</>
  return (
    <ul className="mode-list">
      {modes.map((mode) => (
        <li key={mode.mode_id}>
          {mode.display_name} <span className="muted small">
            {mode.mode_id} · {mode.algorithm} · {mode.enabled ? 'enabled' : 'disabled'}
            {mode.ready_check_enabled ? ` · ready check ${mode.ready_check_timeout_sec}s` : ''}
          </span>
        </li>
      ))}
    </ul>
  )
}
