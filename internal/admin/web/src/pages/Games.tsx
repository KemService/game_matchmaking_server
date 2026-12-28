import { useCallback, useState } from 'react'
import { Eye, Gamepad2, Hash, Pencil, Plus, Power, Trash2 } from 'lucide-react'
import { api, errorMessage } from '../api/client'
import type { Game, GameInput, Mode } from '../api/types'
import { ConfirmDialog, ErrorMessage, StatusBadge, formatTime } from '../components/Feedback'
import { FilterButtons, SelectFilter, TextFilter, useFilters } from '../components/filters'
import { GameForm } from '../components/GameForm'
import { Drawer, Facts, Identity, PageHeader, Row, Table } from '../components/ui'
import { InfiniteFooter, useInfinite } from '../components/useInfinite'
import { useCanWrite } from '../auth'
import { Link, navigate } from '../router'

export function Games() {
  const canWrite = useCanWrite()
  const filters = useFilters()
  const games = useInfinite(
    useCallback((page: number) => api.listGames({ ...filters.params, page }), [filters.params]),
    (game: Game) => game.game_id,
  )
  const [selected, setSelected] = useState<Game>()
  const [creating, setCreating] = useState(false)
  const [createBusy, setCreateBusy] = useState(false)
  const [createError, setCreateError] = useState('')
  const [deleting, setDeleting] = useState<Game | null>(null)
  const [deleteBusy, setDeleteBusy] = useState(false)
  const [deleteError, setDeleteError] = useState('')
  const [toggling, setToggling] = useState(false)
  const [error, setError] = useState('')
  const current = games.items.find((g) => g.game_id === selected?.game_id) ?? selected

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
    setToggling(true)
    setError('')
    try {
      // Giữ bản API trả về để drawer đúng cả khi game rời khỏi bộ lọc.
      setSelected(await api.updateGame(game.game_id, {
        game_code: game.game_code,
        name: game.name,
        description: game.description,
        status: game.status === 'enabled' ? 'disabled' : 'enabled',
        modes: game.modes,
        custom_match_modes: game.custom_match_modes,
        team_match_modes: game.team_match_modes,
      }))
      games.reload()
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setToggling(false)
    }
  }

  async function remove() {
    if (!deleting) return
    setDeleteBusy(true)
    setDeleteError('')
    try {
      await api.deleteGame(deleting.game_id)
      setDeleting(null)
      setSelected(undefined)
      games.reload()
    } catch (err) {
      setDeleteError(errorMessage(err))
    } finally {
      setDeleteBusy(false)
    }
  }

  return (
    <>
      <PageHeader icon={Gamepad2} title="Games">
        <FilterButtons filters={filters}>
          {(draft) => (
            <>
              <TextFilter draft={draft} name="q" label="Search" icon={Hash} placeholder="game_id or name" />
              <SelectFilter draft={draft} name="status" label="Status" options={[['enabled', 'Enabled'], ['disabled', 'Disabled']]} />
            </>
          )}
        </FilterButtons>
        {canWrite && (
          <button type="button" className="button primary" onClick={() => { setCreateError(''); setCreating(true) }}>
            <Plus size={16} />New game
          </button>
        )}
      </PageHeader>

      <Table head={['Name', 'Game code', 'Solo modes', 'Status']}>
        {games.items.map((game) => (
          <Row key={game.game_id} onOpen={() => { setError(''); setSelected(game) }}>
            <td><Identity icon={Gamepad2} name={game.name} sub={game.game_id} /></td>
            <td><code>{game.game_code}</code></td>
            <td>{game.modes?.length ?? 0}</td>
            <td><StatusBadge status={game.status} /></td>
          </Row>
        ))}
      </Table>
      <InfiniteFooter list={games} empty={filters.active ? 'No games match these filters.' : 'No games yet.'} />

      {current && (
        <Drawer title={<><strong>{current.name}</strong><StatusBadge status={current.status} /></>} onClose={() => setSelected(undefined)}>
          <div className="actions">
            <Link to={`/games/${encodeURIComponent(current.game_id)}`} className="button primary">
              {canWrite ? <><Pencil size={16} />Edit</> : <><Eye size={16} />View</>}
            </Link>
            {canWrite && (
              <>
                <button type="button" className="button" disabled={toggling} onClick={() => toggle(current)}>
                  <Power size={16} />{current.status === 'enabled' ? 'Disable' : 'Enable'}
                </button>
                <button type="button" className="button danger" onClick={() => { setDeleteError(''); setDeleting(current) }}>
                  <Trash2 size={16} />Delete
                </button>
              </>
            )}
          </div>
          <ErrorMessage message={error} />
          <Facts items={[
            ['Game ID', <code>{current.game_id}</code>],
            ['Game code', current.game_code],
            ['Description', current.description || '—'],
            ['Created', formatTime(current.created_at)],
            ['Updated', formatTime(current.updated_at)],
            ['Solo Match modes', <ModeList modes={current.modes} />],
            ['Custom Match modes', <ModeList modes={current.custom_match_modes} />],
            ['Team Match modes', <ModeList modes={current.team_match_modes} />],
          ]} />
        </Drawer>
      )}

      {creating && (
        <Drawer wide title={<strong>New game</strong>} onClose={() => { if (!createBusy) setCreating(false) }}>
          <GameForm
            creating
            initial={{ game_id: '', game_code: '', name: '', description: '', status: 'enabled', modes: [] }}
            busy={createBusy}
            apiError={createError}
            submitLabel="Create game"
            onSubmit={create}
            onCancel={() => setCreating(false)}
          />
        </Drawer>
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
    </>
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
            {mode.ready_check_enabled !== false && mode.ready_check_timeout_sec ? ` · ready check ${mode.ready_check_timeout_sec}s` : ''}
          </span>
        </li>
      ))}
    </ul>
  )
}
