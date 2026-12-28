import { useState, type FormEvent } from 'react'
import { KeyRound, Lock, Save } from 'lucide-react'
import { api, errorMessage } from '../api/client'
import { ErrorMessage, SuccessMessage } from '../components/Feedback'
import { Field, PageHeader } from '../components/ui'

export function ChangePassword() {
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState('')
  const [success, setSuccess] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setError('')
    setSuccess('')
    const length = Array.from(next).length
    if (length < 8 || length > 128) {
      setError('New password must be 8 to 128 characters')
      return
    }
    if (next !== confirm) {
      setError('New passwords do not match')
      return
    }
    setBusy(true)
    try {
      await api.changePassword(current, next)
      setCurrent('')
      setNext('')
      setConfirm('')
      setSuccess('Password changed. Other sessions of this account have been signed out.')
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <PageHeader icon={KeyRound} title="Change password" />
      <form className="panel narrow form" onSubmit={submit}>
        <Field label="Current password" icon={Lock} type="password" autoComplete="current-password" value={current}
          onChange={(e) => setCurrent(e.target.value)} required />
        <Field label="New password" icon={Lock} hint="8 to 128 characters" type="password" autoComplete="new-password" value={next}
          onChange={(e) => setNext(e.target.value)} required />
        <Field label="Confirm new password" icon={Lock} type="password" autoComplete="new-password" value={confirm}
          onChange={(e) => setConfirm(e.target.value)} required />
        <ErrorMessage message={error} />
        <SuccessMessage message={success} />
        <div>
          <button type="submit" className="button primary" disabled={busy}>
            <Save size={16} />{busy ? 'Saving…' : 'Change password'}
          </button>
        </div>
      </form>
    </>
  )
}
