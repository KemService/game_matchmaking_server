import { useEffect, useRef, useState } from 'react'
import { api, errorMessage } from '../api/client'
import { ErrorMessage } from './Feedback'

const endpoints = [
  ['register', 'Đăng ký'],
  ['online', 'Báo online'],
  ['offline', 'Báo offline'],
  ['deregister', 'Hủy đăng ký'],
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
      setFeedback('Đã sao chép.')
    } catch {
      input.focus()
      input.select()
      setFeedback('URL đã được chọn. Hãy sao chép thủ công.')
    }
  }

  return (
    <div className="api-url-field">
      <label htmlFor={inputId}>{label} · POST</label>
      <div className="api-url-controls">
        <input className="mono" readOnly value={url} ref={inputRef}
          onFocus={(event) => event.currentTarget.select()} id={inputId} />
        <button type="button" className="btn" aria-label={`Sao chép URL ${label}`}
          onClick={copy}>
          Sao chép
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
    <section className="card" aria-labelledby="game-server-api-title">
      <h2 id="game-server-api-title">API cho Game Logic Server</h2>
      <ErrorMessage message={error} />
      {configuredBase === undefined ? !error && <p role="status">Đang tải địa chỉ API…</p> : (
        <>
          <p>{configuredBase ? 'Địa chỉ API từ cấu hình.' : 'Địa chỉ API lấy từ trang quản trị đang mở.'}</p>
          {isLoopback && (
            <p className="alert alert-warning">
              Game Logic Server chạy trên máy khác cần một địa chỉ API mà nó truy cập được.
              Đặt địa chỉ đó qua GAME_SERVER_API_BASE_URL.
            </p>
          )}
          {endpoints.map(([path, label]) => (
            <EndpointURL key={path} path={path} label={label} base={base} />
          ))}
        </>
      )}
    </section>
  )
}
