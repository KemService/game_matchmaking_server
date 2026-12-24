import { useCallback, useEffect, useState } from 'react'
import { api, errorMessage } from '../api/client'
import type { Game, GameInput } from '../api/types'
import { ConfirmDialog, ErrorMessage, StatusBadge, SuccessMessage, formatTime } from '../components/Feedback'
import { GameForm } from '../components/GameForm'
import { GameServerAPIURLs } from '../components/GameServerAPIURLs'
import { RegistrationKeys } from '../components/RegistrationKeys'
import { ServersPanel } from '../components/ServersPanel'
import { useCanWrite } from '../auth'
import { Link, navigate, useLocation } from '../router'

type Tab = 'config' | 'keys' | 'servers'

const tabs: { id: Tab; label: string }[] = [
  { id: 'config', label: 'Cấu hình' },
  { id: 'keys', label: 'Registration Keys' },
  { id: 'servers', label: 'Máy chủ' },
]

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
      setSaved('Đã lưu cấu hình game.')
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
    <div>
      <div className="breadcrumb">
        <Link to="/games">Danh sách game</Link> / {gameId}
      </div>
      <div className="page-header">
        <h1>
          {game ? game.name : gameId} {game && <StatusBadge status={game.status} />}
        </h1>
        {game && (
          <div className="actions">
            <span className="muted small">Cập nhật {formatTime(game.updated_at)}</span>
            {canWrite && (
              <button
                type="button"
                className="btn btn-danger-outline"
                onClick={() => {
                  setDeleteError('')
                  setDeleting(true)
                }}
              >
                Xóa game
              </button>
            )}
          </div>
        )}
      </div>

      <ErrorMessage message={loadError} />

      <div className="tabs" role="tablist">
        {tabs.map((t) => (
          <Link
            key={t.id}
            to={t.id === 'config' ? base : `${base}?tab=${t.id}`}
            className={tab === t.id ? 'tab active' : 'tab'}
          >
            {t.label}
          </Link>
        ))}
      </div>

      {game && tab === 'config' && (
        <section className="card">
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
            submitLabel="Lưu thay đổi"
            onSubmit={save}
          />
        </section>
      )}
      {game && tab === 'keys' && (
        <>
          <section className="card">
            <RegistrationKeys gameId={gameId} />
          </section>
          <GameServerAPIURLs />
        </>
      )}
      {game && tab === 'servers' && (
        <section className="card">
          <ServersPanel fixedGameID={gameId} showGameFilter={false} />
        </section>
      )}
      {!game && !loadError && <p className="muted">Đang tải…</p>}

      {deleting && (
        <ConfirmDialog
          title="Xóa game"
          message={
            <>
              Xóa game <strong>{gameId}</strong>? Registration Key và máy chủ của game cũng sẽ bị xóa.
            </>
          }
          confirmLabel="Xóa"
          danger
          busy={deleteBusy}
          error={deleteError}
          onConfirm={remove}
          onCancel={() => setDeleting(false)}
        />
      )}
    </div>
  )
}
