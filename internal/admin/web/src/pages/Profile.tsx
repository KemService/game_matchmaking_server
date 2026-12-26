import { useState, type FormEvent } from 'react'
import { Save, UserRound } from 'lucide-react'
import { api, ApiError, errorMessage } from '../api/client'
import { useCurrentUser } from '../auth'
import { ErrorMessage, SuccessMessage } from '../components/Feedback'
import { ProfileFields, profileError } from '../components/ProfileFields'
import { Field, PageHeader } from '../components/ui'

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
    <>
      <PageHeader icon={UserRound} title="Profile" />
      <form className="panel narrow form" onSubmit={submit}>
        <Field label="Username" icon={UserRound} value={user?.username ?? ''} disabled />
        <ProfileFields displayName={displayName} email={email} onDisplayName={setDisplayName} onEmail={setEmail} />
        <ErrorMessage message={error} />
        <SuccessMessage message={success} />
        <div>
          <button type="submit" className="button primary" disabled={busy}>
            <Save size={16} />{busy ? 'Saving…' : 'Save'}
          </button>
        </div>
      </form>
    </>
  )
}
