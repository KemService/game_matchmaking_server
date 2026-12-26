import { useState, type FormEvent } from 'react'
import { api, ApiError, errorMessage } from '../api/client'
import { useCurrentUser } from '../auth'
import { ErrorMessage, SuccessMessage } from '../components/Feedback'
import { ProfileFields, profileError } from '../components/ProfileFields'

export function Profile({ onSaved }: { onSaved: () => void }) {
  const user = useCurrentUser()
  const [displayName, setDisplayName] = useState(user?.display_name ?? '')
  const [email, setEmail] = useState(user?.email ?? '')
  const [error, setError] = useState('')
  const [success, setSuccess] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setSuccess('')
    const invalid = profileError(displayName, email)
    setError(invalid)
    if (invalid) return
    setBusy(true)
    try {
      const saved = await api.updateProfile({ display_name: displayName.trim(), email: email.trim() })
      setDisplayName(saved.display_name)
      setEmail(saved.email)
      setSuccess('Profile saved.')
      onSaved()
    } catch (err) {
      setError(err instanceof ApiError && err.code === 'CONFLICT' ? 'Email is already in use' : errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div>
      <div className="page-header">
        <h1>Profile</h1>
      </div>
      <form className="card form form-narrow" onSubmit={submit}>
        <label>
          Username
          <input value={user?.username ?? ''} disabled />
        </label>
        <ProfileFields displayName={displayName} email={email} onDisplayName={setDisplayName} onEmail={setEmail} />
        <ErrorMessage message={error} />
        <SuccessMessage message={success} />
        <div className="actions">
          <button type="submit" className="btn btn-primary" disabled={busy}>
            {busy ? 'Saving…' : 'Save'}
          </button>
        </div>
      </form>
    </div>
  )
}
