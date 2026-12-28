import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'
import { Ban, Copy, KeyRound, Plus } from 'lucide-react'
import { api, errorMessage } from '../api/client'
import type { RegistrationKey } from '../api/types'
import { useCanWrite } from '../auth'
import { ConfirmDialog, ErrorMessage, StatusBadge, SuccessMessage, formatTime } from './Feedback'
import { Drawer, EmptyState, Facts, Field, Identity, Loading, Modal, Notice, Row, Table } from './ui'

const masked = (key: RegistrationKey) => `${key.key_prefix}…${key.key_last4}`
const status = (key: RegistrationKey) => <StatusBadge status={key.revoked_at ? 'revoked' : 'active'} />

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
    <Modal title={<strong>New Registration Key</strong>} onClose={onClose}>
      <Notice tone="warn">This key is shown only once. Copy and store it before closing this dialog.</Notice>
      <input ref={inputRef} className="mono" readOnly value={secret} onFocus={(e) => e.target.select()} />
      <ErrorMessage message={copyError} />
      {copied && <SuccessMessage message="Key copied." />}
      <div className="actions actions-end">
        <button type="button" className="button primary" onClick={copy}>
          <Copy size={16} />Copy
        </button>
        <button type="button" className="button" onClick={onClose}>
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
  const [selectedID, setSelectedID] = useState<string>()
  const selected = items.find((key) => key.id === selectedID)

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
      setSelectedID(undefined)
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
        <h2>Registration Keys</h2>
        {canWrite && (
          <button type="button" className="button primary" onClick={() => { setCreateError(''); setCreating(true) }}>
            <Plus size={16} />New key
          </button>
        )}
      </div>
      <ErrorMessage message={error} />
      {items.length === 0 ? (loading ? <Loading /> : <EmptyState icon={KeyRound}>No Registration Keys yet</EmptyState>) : (
        <Table head={['Name', 'Region', 'Status']}>
          {items.map((key) => (
            <Row key={key.id} onOpen={() => setSelectedID(key.id)}>
              <td><Identity icon={KeyRound} name={key.name || 'Unnamed'} sub={masked(key)} /></td>
              <td>{key.region ?? 'All regions'}</td>
              <td>{status(key)}</td>
            </Row>
          ))}
        </Table>
      )}

      {selected && (
        <Drawer title={<><strong>{selected.name || 'Unnamed'}</strong>{status(selected)}</>} onClose={() => setSelectedID(undefined)}>
          <Facts items={[
            ['Key', <code>{masked(selected)}</code>],
            ['Region', selected.region ?? 'All regions'],
            ['Auto-approve', selected.auto_approve ? 'Yes' : 'No'],
            ['Created by', selected.created_by],
            ['Created', formatTime(selected.created_at)],
            ['Last used', formatTime(selected.last_used_at)],
            ['Revoked at', formatTime(selected.revoked_at)],
          ]} />
          {canWrite && !selected.revoked_at && (
            <button type="button" className="button danger" onClick={() => { setRevokeError(''); setRevoking(selected) }}>
              <Ban size={16} />Revoke
            </button>
          )}
        </Drawer>
      )}

      {creating && (
        <Drawer title={<strong>New Registration Key</strong>} onClose={() => { if (!createBusy) setCreating(false) }}>
          <form className="form" onSubmit={create}>
            <Field label="Name" value={name} maxLength={100} onChange={(e) => setName(e.target.value)} placeholder="sg cluster" />
            <Field label="Region" value={region} onChange={(e) => setRegion(e.target.value)} placeholder="Empty = all regions" />
            <label className="checkbox">
              <input type="checkbox" checked={autoApprove} onChange={(e) => setAutoApprove(e.target.checked)} />
              Auto-approve servers that register with this key
            </label>
            <ErrorMessage message={createError} />
            <div className="actions actions-end">
              <button type="button" className="button" onClick={() => setCreating(false)} disabled={createBusy}>
                Cancel
              </button>
              <button type="submit" className="button primary" disabled={createBusy}>
                {createBusy ? 'Creating…' : 'Create'}
              </button>
            </div>
          </form>
        </Drawer>
      )}

      {newKey !== null && <KeyCreatedDialog secret={newKey} onClose={() => setNewKey(null)} />}

      {revoking && (
        <ConfirmDialog
          title="Revoke Registration Key"
          message={
            <>
              Revoke key <strong className="mono">{masked(revoking)}</strong>? Servers already registered with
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
