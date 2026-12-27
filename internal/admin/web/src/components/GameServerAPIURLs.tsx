import { useEffect, useRef, useState } from 'react'
import { api, errorMessage } from '../api/client'
import { ErrorMessage } from './Feedback'
import { Notice } from './ui'

const endpoints = [
  ['register', 'Register server'],
  ['online', 'Report online'],
  ['offline', 'Report offline'],
  ['match-end', 'Report match end'],
  ['deregister', 'Deregister server'],
] as const

function EndpointURL({ path, label, base }: { path: string; label: string; base: string }) {
  const [feedback, setFeedback] = useState('')
  const inputRef = useRef<HTMLInputElement>(null)
  const url = `${base}/api/internal/servers/${path}`
  const inputId = `game-server-api-${path}`

  async function copy() {
    const input = inputRef.current
    if (!input) return
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(url)
      } else {
        input.focus()
        input.select()
        if (!document.execCommand('copy')) throw new Error('copy failed')
      }
      setFeedback('Copied.')
    } catch {
      input.focus()
      input.select()
      setFeedback('URL selected. Copy it manually.')
    }
  }

  return (
    <div className="api-url-field">
      <label htmlFor={inputId}>{label} · POST</label>
      <div className="api-url-controls">
        <input className="mono" readOnly value={url} ref={inputRef}
          onFocus={(event) => event.currentTarget.select()} id={inputId} />
        <button type="button" className="button" aria-label={`Copy ${label} URL`}
          onClick={copy}>
          Copy
        </button>
      </div>
      <span role="status">{feedback}</span>
    </div>
  )
}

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
            <EndpointURL key={path} path={path} label={label} base={base} />
          ))}
        </>
      )}
    </section>
  )
}
