import { useEffect, useState } from 'react'
import { Activity, Plug } from 'lucide-react'
import { api, errorMessage } from '../api/client'
import type { UserServiceConfig, UserServiceHealth } from '../api/types'
import { CopyURL } from '../components/CopyURL'
import { ErrorMessage, formatTime } from '../components/Feedback'
import { Badge, Facts, Loading, Modal, Notice, PageHeader } from '../components/ui'

export function UserService() {
  const [config, setConfig] = useState<UserServiceConfig>()
  const [loadError, setLoadError] = useState('')
  const [health, setHealth] = useState<UserServiceHealth>()
  const [checkError, setCheckError] = useState('')
  const [checking, setChecking] = useState(false)
  const [showResult, setShowResult] = useState(false)

  useEffect(() => {
    const controller = new AbortController()
    api.userService(controller.signal).then((value) => {
      if (!controller.signal.aborted) setConfig(value)
    }).catch((err: unknown) => {
      if (!controller.signal.aborted) setLoadError(errorMessage(err))
    })
    return () => controller.abort()
  }, [])

  async function check() {
    setShowResult(true)
    setChecking(true)
    setCheckError('')
    setHealth(undefined)
    try {
      setHealth(await api.checkUserService())
    } catch (err) {
      setCheckError(errorMessage(err))
    } finally {
      setChecking(false)
    }
  }

  return (
    <>
      <PageHeader icon={Plug} title="User Service">
        <button type="button" className="button primary" disabled={checking || !config} onClick={check}>
          <Activity size={16} />{checking ? 'Checking…' : 'Check status'}
        </button>
      </PageHeader>
      <ErrorMessage message={loadError} />
      {!config ? !loadError && <Loading /> : (
        <>
          {!config.auth_enabled && (
            <Notice tone="warn">
              Player authentication is off (AUTH_MODE=disabled), so Matchmaking does not call the User Service.
            </Notice>
          )}
          <section className="panel section" aria-labelledby="user-service-settings">
            <h2 id="user-service-settings">Connection</h2>
            <Facts items={[
              ['Authentication', config.auth_enabled ? 'Enabled' : 'Disabled'],
              ['Service secret', config.secret_configured ? 'Set' : 'Not set'],
              ['Timeout', `${config.timeout_ms} ms`],
              ['Max response per player', `${config.max_response_kb} KB`],
            ]} />
          </section>
          <section className="panel section" aria-labelledby="user-service-urls">
            <h2 id="user-service-urls">API URLs</h2>
            <p className="muted">Set with environment variables. Restart the services after changing them.</p>
            {config.endpoints.map((e) => (
              <CopyURL key={e.env} name={e.name} url={e.url}
                label={<>{e.name} · {e.method} · <code>{e.env}</code></>} />
            ))}
          </section>
        </>
      )}
      {showResult && (
        <Modal title={<strong>Account Service status</strong>} onClose={() => setShowResult(false)}>
          {checking && <p role="status">Checking…</p>}
          <ErrorMessage message={checkError} />
          {health && (
            <>
              <Facts items={[
                ['Status', <Badge tone={health.healthy ? 'ok' : 'bad'}>{health.healthy ? 'Healthy' : 'Unhealthy'}</Badge>],
                ['HTTP status', health.status_code || '—'],
                ['Latency', `${health.latency_ms} ms`],
                ['Checked at', formatTime(health.checked_at)],
              ]} />
              {!health.healthy && (
                <Notice tone="bad">{[health.error_code, health.error].filter(Boolean).join(': ')}</Notice>
              )}
            </>
          )}
          <div className="actions actions-end">
            <button type="button" className="button primary" disabled={checking} onClick={check}>Check again</button>
            <button type="button" className="button" onClick={() => setShowResult(false)}>Close</button>
          </div>
        </Modal>
      )}
    </>
  )
}
