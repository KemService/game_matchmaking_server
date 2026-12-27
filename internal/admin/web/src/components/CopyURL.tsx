import { useId, useRef, useState, type ReactNode } from 'react'

// Ô URL chỉ đọc kèm nút Copy; copy được cả khi trang không chạy trên HTTPS.
export function CopyURL({ label, name, url }: { label: ReactNode; name: string; url: string }) {
  const [feedback, setFeedback] = useState('')
  const inputRef = useRef<HTMLInputElement>(null)
  const inputId = useId()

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
      <label htmlFor={inputId}>{label}</label>
      <div className="api-url-controls">
        <input className="mono" readOnly value={url} placeholder="Not set" ref={inputRef}
          onFocus={(event) => event.currentTarget.select()} id={inputId} />
        <button type="button" className="button" aria-label={`Copy ${name} URL`} disabled={!url} onClick={copy}>
          Copy
        </button>
      </div>
      <span role="status">{feedback}</span>
    </div>
  )
}
