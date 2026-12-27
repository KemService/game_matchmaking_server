import { useEffect, useState } from 'react'
import { api, errorMessage } from '../api/client'
import { CopyURL } from './CopyURL'
import { ErrorMessage } from './Feedback'
import { Notice } from './ui'

const endpoints = [
  ['register', 'Register server'],
  ['online', 'Report online'],
  ['offline', 'Report offline'],
  ['match-end', 'Report match end'],
  ['deregister', 'Deregister server'],
] as const

export function GameServerAPIURLs() {
  const [configuredBase, setConfiguredBase] = useState<string>()
  const [error, setError] = useState('')

  useEffect(() => {
    const controller = new AbortController()
    api.gameServerAPIAddress(controller.signal).then(({ base_url }) => {
      if (!controller.signal.aborted) setConfiguredBase(base_url)
    }).catch((err: unknown) => {
      if (!controller.signal.aborted) setError(errorMessage(err))
    })
    return () => controller.abort()
  }, [])

  const base = configuredBase || window.location.origin
  const host = new URL(base).hostname.toLowerCase().replace(/\.$/, '')
  const isLoopback = host === 'localhost' || host.endsWith('.localhost')
    || /^127(?:\.\d{1,3}){3}$/.test(host) || host === '[::1]'

  return (
    <section className="panel section" aria-labelledby="game-server-api-title">
      <h2 id="game-server-api-title">Game Logic Server API</h2>
      <ErrorMessage message={error} />
      {configuredBase === undefined ? !error && <p role="status">Loading API address…</p> : (
        <>
          <p>{configuredBase ? 'API address from configuration.' : 'API address taken from the current admin page.'}</p>
          {isLoopback && (
            <Notice tone="warn">
              A Game Logic Server on another machine needs an API address it can reach.
              Set that address with ADMIN_API_ADVERTISED_URL.
            </Notice>
          )}
          {endpoints.map(([path, label]) => (
            <CopyURL key={path} name={label} label={`${label} · POST`} url={`${base}/api/internal/servers/${path}`} />
          ))}
        </>
      )}
    </section>
  )
}
