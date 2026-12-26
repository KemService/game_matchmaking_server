import { useState, type FormEvent } from 'react'
import { api, ApiError, errorMessage } from '../api/client'
import { ErrorMessage } from '../components/Feedback'
import { ProfileFields, profileError } from '../components/ProfileFields'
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
    <div className="login-page">
      <form className="login-card" onSubmit={submit}>
        <h1>Create an admin account</h1>
        <p className="muted small">New accounts must be approved by root before use.</p>
        <label>
          Username
          <input
            name="username"
            autoComplete="username"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            autoFocus
            required
          />
        </label>
        <ProfileFields displayName={displayName} email={email} onDisplayName={setDisplayName} onEmail={setEmail} />
        <label>
          Password
          <input
            name="password"
            type="password"
            autoComplete="new-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
          />
          <span className="muted small">8 to 128 characters</span>
        </label>
        <label>
          Confirm password
          <input
            name="confirm"
            type="password"
            autoComplete="new-password"
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
            required
          />
        </label>
        <ErrorMessage message={error} />
        <button type="submit" className="btn btn-primary btn-block" disabled={busy}>
          {busy ? 'Registering…' : 'Register'}
        </button>
        <p className="auth-switch">
          Already have an account? <Link to="/login">Sign in</Link>
        </p>
      </form>
    </div>
  )
}
