import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'
import { api, errorMessage } from '../api/client'
import type { RegistrationKey } from '../api/types'
import { useCanWrite } from '../auth'
import { ConfirmDialog, ErrorMessage, Modal, SuccessMessage, formatTime } from './Feedback'

function KeyCreatedDialog({ secret, onClose }: { secret: string; onClose: () => void }) {
  const [copied, setCopied] = useState(false)
  const [copyError, setCopyError] = useState('')
  const inputRef = useRef<HTMLInputElement>(null)

  async function copy() {
    setCopyError('')
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(secret)
      } else {
        const input = inputRef.current
        if (!input) throw new Error('clipboard unavailable')
        input.select()
        if (!document.execCommand('copy')) throw new Error('copy failed')
      }
      setCopied(true)
    } catch {
      inputRef.current?.select()
      setCopyError('Không tự sao chép được. Key đã được chọn, hãy nhấn Ctrl+C.')
    }
  }

  return (
    <Modal title="Registration Key mới" onClose={onClose}>
      <p className="alert alert-warning">
        Key chỉ hiển thị một lần này. Hãy sao chép và lưu lại trước khi đóng hộp thoại.
      </p>
      <input ref={inputRef} className="mono key-value" readOnly value={secret} onFocus={(e) => e.target.select()} />
      <ErrorMessage message={copyError} />
      {copied && <SuccessMessage message="Đã sao chép key." />}
      <div className="actions actions-end">
        <button type="button" className="btn btn-primary" onClick={copy}>
          Sao chép
        </button>
        <button type="button" className="btn" onClick={onClose}>
          Đóng
        </button>
      </div>
    </Modal>
  )
}

export function RegistrationKeys({ gameId }: { gameId: string }) {
  const canWrite = useCanWrite()
  const [items, setItems] = useState<RegistrationKey[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [creating, setCreating] = useState(false)
  const [name, setName] = useState('')
  const [region, setRegion] = useState('')
  const [autoApprove, setAutoApprove] = useState(true)
  const [createBusy, setCreateBusy] = useState(false)
  const [createError, setCreateError] = useState('')
  const [newKey, setNewKey] = useState<string | null>(null)
  const [revoking, setRevoking] = useState<RegistrationKey | null>(null)
  const [revokeBusy, setRevokeBusy] = useState(false)
  const [revokeError, setRevokeError] = useState('')

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const result = await api.listKeys(gameId)
      setItems(result.items ?? [])
      setError('')
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setLoading(false)
    }
  }, [gameId])

  useEffect(() => {
    void load()
  }, [load])

  async function create(event: FormEvent) {
    event.preventDefault()
    setCreateBusy(true)
    setCreateError('')
    try {
      const result = await api.createKey(gameId, {
        name: name.trim(),
        region: region.trim() ? region.trim() : null,
        auto_approve: autoApprove,
      })
      setCreating(false)
      setNewKey(result.key)
      setName('')
      setRegion('')
      setAutoApprove(true)
      await load()
    } catch (err) {
      setCreateError(errorMessage(err))
    } finally {
      setCreateBusy(false)
    }
  }

  async function revoke() {
    if (!revoking) return
    setRevokeBusy(true)
    setRevokeError('')
    try {
      await api.revokeKey(revoking.id)
      setRevoking(null)
      await load()
    } catch (err) {
      setRevokeError(errorMessage(err))
    } finally {
      setRevokeBusy(false)
    }
  }

  return (
    <section>
      <div className="section-header">
        <h3>Registration Keys</h3>
        {canWrite && (
          <button
            type="button"
            className="btn btn-primary"
            onClick={() => {
              setCreateError('')
              setCreating(true)
            }}
          >
            + Tạo key
          </button>
        )}
      </div>
      <ErrorMessage message={error} />
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Tên</th>
              <th>Key</th>
              <th>Region</th>
              <th>Tự duyệt</th>
              <th>Người tạo</th>
              <th>Ngày tạo</th>
              <th>Dùng lần cuối</th>
              <th>Trạng thái</th>
              <th>Thao tác</th>
            </tr>
          </thead>
          <tbody>
            {items.length === 0 && (
              <tr>
                <td colSpan={9} className="empty">
                  {loading ? 'Đang tải…' : 'Chưa có Registration Key'}
                </td>
              </tr>
            )}
            {items.map((key) => (
              <tr key={key.id} className={key.revoked_at ? 'row-muted' : ''}>
                <td>{key.name || <span className="muted">—</span>}</td>
                <td className="mono">
                  {key.key_prefix}…{key.key_last4}
                </td>
                <td>{key.region ?? <span className="muted">Mọi region</span>}</td>
                <td>{key.auto_approve ? 'Có' : 'Không'}</td>
                <td>{key.created_by}</td>
                <td>{formatTime(key.created_at)}</td>
                <td>{formatTime(key.last_used_at)}</td>
                <td>
                  {key.revoked_at ? (
                    <span className="badge badge-disabled">Đã thu hồi {formatTime(key.revoked_at)}</span>
                  ) : (
                    <span className="badge badge-enabled">Đang dùng</span>
                  )}
                </td>
                <td>
                  {canWrite && !key.revoked_at && (
                    <button
                      type="button"
                      className="btn btn-small btn-danger-outline"
                      onClick={() => {
                        setRevokeError('')
                        setRevoking(key)
                      }}
                    >
                      Thu hồi
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {creating && (
        <Modal title="Tạo Registration Key" onClose={() => setCreating(false)}>
          <form className="form" onSubmit={create}>
            <label>
              Tên
              <input value={name} maxLength={100} onChange={(e) => setName(e.target.value)} placeholder="sg cluster" />
            </label>
            <label>
              Region
              <input value={region} onChange={(e) => setRegion(e.target.value)} placeholder="Để trống = mọi region" />
            </label>
            <label className="checkbox">
              <input type="checkbox" checked={autoApprove} onChange={(e) => setAutoApprove(e.target.checked)} />
              Tự động duyệt máy chủ đăng ký bằng key này
            </label>
            <ErrorMessage message={createError} />
            <div className="actions actions-end">
              <button type="button" className="btn" onClick={() => setCreating(false)} disabled={createBusy}>
                Hủy
              </button>
              <button type="submit" className="btn btn-primary" disabled={createBusy}>
                {createBusy ? 'Đang tạo…' : 'Tạo'}
              </button>
            </div>
          </form>
        </Modal>
      )}

      {newKey !== null && <KeyCreatedDialog secret={newKey} onClose={() => setNewKey(null)} />}

      {revoking && (
        <ConfirmDialog
          title="Thu hồi Registration Key"
          message={
            <>
              Thu hồi key <strong className="mono">{revoking.key_prefix}…{revoking.key_last4}</strong>? Máy chủ đã đăng ký bằng
              key này giữ nguyên trạng thái.
            </>
          }
          confirmLabel="Thu hồi"
          danger
          busy={revokeBusy}
          error={revokeError}
          onConfirm={revoke}
          onCancel={() => setRevoking(null)}
        />
      )}
    </section>
  )
}
