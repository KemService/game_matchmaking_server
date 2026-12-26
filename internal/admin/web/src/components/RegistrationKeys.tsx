import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'
import { api, errorMessage } from '../api/client'
import type { RegistrationKey } from '../api/types'
import { useCanWrite } from '../auth'
import { CardList, Details, ExpandableCard } from './ExpandableCard'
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
      setCopyError('Could not copy automatically. The key is selected; press Ctrl+C.')
    }
  }

  return (
    <Modal title="New Registration Key" onClose={onClose}>
      <p className="alert alert-warning">
        This key is shown only once. Copy and store it before closing this dialog.
      </p>
      <input ref={inputRef} className="mono key-value" readOnly value={secret} onFocus={(e) => e.target.select()} />
      <ErrorMessage message={copyError} />
      {copied && <SuccessMessage message="Key copied." />}
      <div className="actions actions-end">
        <button type="button" className="btn btn-primary" onClick={copy}>
          Copy
        </button>
        <button type="button" className="btn" onClick={onClose}>
          Close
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
            + New key
          </button>
        )}
      </div>
      <ErrorMessage message={error} />
      <CardList empty={items.length === 0} loading={loading} emptyText="No Registration Keys yet">
        {items.map((key) => {
          const masked = `${key.key_prefix}…${key.key_last4}`
          return (
            <ExpandableCard
              key={key.id}
              name={key.name || masked}
              title={key.name || 'Unnamed'}
              tone={key.revoked_at ? 'muted' : undefined}
              badges={key.revoked_at
                ? <span className="badge badge-disabled">Revoked</span>
                : <span className="badge badge-enabled">Active</span>}
              subtitle={<span className="mono">{masked}</span>}
              facts={[['Region', key.region ?? 'All regions']]}
              actions={canWrite && !key.revoked_at && (
                <button
                  type="button"
                  className="btn btn-small btn-danger-outline"
                  onClick={() => {
                    setRevokeError('')
                    setRevoking(key)
                  }}
                >
                  Revoke
                </button>
              )}
            >
              <Details items={[
                ['Auto-approve', key.auto_approve ? 'Yes' : 'No'],
                ['Created by', key.created_by],
                ['Created', formatTime(key.created_at)],
                ['Last used', formatTime(key.last_used_at)],
                ['Revoked at', formatTime(key.revoked_at)],
              ]} />
            </ExpandableCard>
          )
        })}
      </CardList>

      {creating && (
        <Modal title="New Registration Key" onClose={() => setCreating(false)}>
          <form className="form" onSubmit={create}>
            <label>
              Name
              <input value={name} maxLength={100} onChange={(e) => setName(e.target.value)} placeholder="sg cluster" />
            </label>
            <label>
              Region
              <input value={region} onChange={(e) => setRegion(e.target.value)} placeholder="Empty = all regions" />
            </label>
            <label className="checkbox">
              <input type="checkbox" checked={autoApprove} onChange={(e) => setAutoApprove(e.target.checked)} />
              Auto-approve servers that register with this key
            </label>
            <ErrorMessage message={createError} />
            <div className="actions actions-end">
              <button type="button" className="btn" onClick={() => setCreating(false)} disabled={createBusy}>
                Cancel
              </button>
              <button type="submit" className="btn btn-primary" disabled={createBusy}>
                {createBusy ? 'Creating…' : 'Create'}
              </button>
            </div>
          </form>
        </Modal>
      )}

      {newKey !== null && <KeyCreatedDialog secret={newKey} onClose={() => setNewKey(null)} />}

      {revoking && (
        <ConfirmDialog
          title="Revoke Registration Key"
          message={
            <>
              Revoke key <strong className="mono">{revoking.key_prefix}…{revoking.key_last4}</strong>? Servers already registered with
              this key keep their state.
            </>
          }
          confirmLabel="Revoke"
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
