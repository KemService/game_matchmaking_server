import { useState, type FormEvent } from 'react'
import { Lock, Server, UserPlus, UserRound } from 'lucide-react'
import { api, ApiError, errorMessage } from '../api/client'
import { ErrorMessage } from '../components/Feedback'
import { ProfileFields, profileError } from '../components/ProfileFields'
import { Field } from '../components/ui'
import { Link, navigate } from '../router'

const usernamePattern = /^[a-zA-Z0-9._-]{3,64}$/

export function Register({ onRegistered }: { onRegistered: () => void }) {
  const [username, setUsername] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setError('')
    const name = username.trim()
    if (!usernamePattern.test(name)) {
      setError('Username must be 3–64 characters: letters, digits, dots, underscores or hyphens')
      return
    }
    const invalid = profileError(displayName, email)
    if (invalid) {
      setError(invalid)
      return
    }
    const length = Array.from(password).length
    if (length < 8 || length > 128) {
      setError('Password must be 8 to 128 characters')
      return
    }
    if (password !== confirm) {
      setError('Passwords do not match')
      return
    }
    setBusy(true)
    try {
      await api.register({ username: name, password, display_name: displayName.trim(), email: email.trim() })
      onRegistered()
      navigate('/', true)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'CONFLICT') {
        setError(err.details?.field === 'email' ? 'Email is already in use' : 'Username is already taken')
      } else {
        setError(errorMessage(err))
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <main className="auth">
      <div className="panel">
        <div className="center">
          <span className="logo"><Server size={24} /></span>
          <h1>Matchmaking Admin</h1>
          <p className="muted">Create admin account</p>
        </div>
        <form className="form" onSubmit={submit}>
          <Field label="Username" icon={UserRound} name="username" autoComplete="username" value={username}
            onChange={(e) => setUsername(e.target.value)} autoFocus required />
          <ProfileFields displayName={displayName} email={email} onDisplayName={setDisplayName} onEmail={setEmail} />
          <Field label="Password" icon={Lock} hint="8 to 128 characters" name="password" type="password" autoComplete="new-password"
            value={password} onChange={(e) => setPassword(e.target.value)} required />
          <Field label="Confirm password" icon={Lock} name="confirm" type="password" autoComplete="new-password"
            value={confirm} onChange={(e) => setConfirm(e.target.value)} required />
          <p className="muted">New accounts must be approved by root before use.</p>
          <ErrorMessage message={error} />
          <button type="submit" className="button primary block" disabled={busy}>
            <UserPlus size={16} />{busy ? 'Registering…' : 'Register'}
          </button>
        </form>
        <p className="auth-switch">
          Already have an account? <Link to="/login">Sign in</Link>
        </p>
      </div>
    </main>
  )
}
