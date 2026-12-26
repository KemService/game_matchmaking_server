import { useCallback, useEffect, useState } from 'react'
import { Gamepad2, KeyRound, Server, SlidersHorizontal, Trash2 } from 'lucide-react'
import { api, errorMessage } from '../api/client'
import type { Game, GameInput } from '../api/types'
import { ConfirmDialog, ErrorMessage, StatusBadge, SuccessMessage, formatTime } from '../components/Feedback'
import { GameForm } from '../components/GameForm'
import { GameServerAPIURLs } from '../components/GameServerAPIURLs'
import { RegistrationKeys } from '../components/RegistrationKeys'
import { ServersPanel } from '../components/ServersPanel'
import { Loading, PageHeader } from '../components/ui'
import { useCanWrite } from '../auth'
import { Link, navigate, useLocation } from '../router'

type Tab = 'config' | 'keys' | 'servers'

const tabs = [
  { id: 'config', label: 'Configuration', icon: SlidersHorizontal },
  { id: 'keys', label: 'Registration Keys', icon: KeyRound },
  { id: 'servers', label: 'Servers', icon: Server },
] as const

export function GameDetail({ gameId }: { gameId: string }) {
  const canWrite = useCanWrite()
  const location = useLocation()
  const queryTab = new URLSearchParams(location.split('?')[1] ?? '').get('tab')
  const tab: Tab = queryTab === 'keys' || queryTab === 'servers' ? queryTab : 'config'

  const [game, setGame] = useState<Game | null>(null)
  const [loadError, setLoadError] = useState('')
  const [saveBusy, setSaveBusy] = useState(false)
  const [saveError, setSaveError] = useState('')
  const [saved, setSaved] = useState('')
  const [formVersion, setFormVersion] = useState(0)
  const [deleting, setDeleting] = useState(false)
  const [deleteBusy, setDeleteBusy] = useState(false)
  const [deleteError, setDeleteError] = useState('')

  const load = useCallback(async () => {
    try {
      const result = await api.getGame(gameId)
      setGame(result)
      setLoadError('')
    } catch (err) {
      setLoadError(errorMessage(err))
    }
  }, [gameId])

  useEffect(() => {
    setGame(null)
    void load()
  }, [load])

  async function save(body: GameInput) {
    setSaveBusy(true)
    setSaveError('')
    setSaved('')
    try {
      const updated = await api.updateGame(gameId, body)
      setGame(updated)
      setFormVersion((v) => v + 1)
      setSaved('Game configuration saved.')
    } catch (err) {
      setSaveError(errorMessage(err))
    } finally {
      setSaveBusy(false)
    }
  }

  async function remove() {
    setDeleteBusy(true)
    setDeleteError('')
    try {
      await api.deleteGame(gameId)
      navigate('/games')
    } catch (err) {
      setDeleteError(errorMessage(err))
    } finally {
      setDeleteBusy(false)
    }
  }

  const base = `/games/${encodeURIComponent(gameId)}`

  return (
    <>
      <div className="breadcrumb">
        <Link to="/games">Games</Link> / {gameId}
      </div>
      <PageHeader icon={Gamepad2} title={<>{game ? game.name : gameId} {game && <StatusBadge status={game.status} />}</>}>
        {game && <span className="muted small">Updated {formatTime(game.updated_at)}</span>}
        {game && canWrite && (
          <button type="button" className="button danger" onClick={() => { setDeleteError(''); setDeleting(true) }}>
            <Trash2 size={16} />Delete game
          </button>
        )}
      </PageHeader>

      <ErrorMessage message={loadError} />

      <nav className="tabs" aria-label="Game sections">
        {tabs.map(({ id, label, icon: Icon }) => (
          <Link key={id} to={id === 'config' ? base : `${base}?tab=${id}`} aria-current={tab === id ? 'page' : undefined}>
            <Icon size={16} />{label}
          </Link>
        ))}
      </nav>

      {game && tab === 'config' && (
        <section className="panel">
          <SuccessMessage message={saved} />
          <GameForm
            readOnly={!canWrite}
            key={`${game.game_id}-${formVersion}`}
            creating={false}
            initial={{
              game_id: game.game_id,
              game_code: game.game_code ?? '',
              name: game.name,
              description: game.description ?? '',
              status: game.status,
              modes: game.modes ?? [],
              custom_match_modes: game.custom_match_modes,
              team_match_modes: game.team_match_modes,
            }}
            busy={saveBusy}
            apiError={saveError}
            submitLabel="Save changes"
            onSubmit={save}
          />
        </section>
      )}
      {game && tab === 'keys' && (
        <>
          <section className="section">
            <RegistrationKeys gameId={gameId} />
          </section>
          <GameServerAPIURLs />
        </>
      )}
      {game && tab === 'servers' && (
        <ServersPanel fixedGameID={gameId} />
      )}
      {!game && !loadError && <Loading />}

      {deleting && (
        <ConfirmDialog
          title="Delete game"
          message={
            <>
              Delete game <strong>{gameId}</strong>? Its Registration Keys and servers will also be deleted.
            </>
          }
          confirmLabel="Delete"
          danger
          busy={deleteBusy}
          error={deleteError}
          onConfirm={remove}
          onCancel={() => setDeleting(false)}
        />
      )}
    </>
  )
}
