import { useState, type FormEvent } from 'react'
import { Lock, LogIn, Server, UserRound } from 'lucide-react'
import { api, errorMessage } from '../api/client'
import { ErrorMessage } from '../components/Feedback'
import { Field } from '../components/ui'
import { Link, navigate } from '../router'

function nextPath(): string {
  const next = new URLSearchParams(window.location.search).get('next')
  if (next && next.startsWith('/') && !next.startsWith('//') && !next.startsWith('/login')) return next
  return '/'
}

export function Login({ onLoggedIn }: { onLoggedIn: () => void }) {
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      await api.login(username.trim(), password)
      onLoggedIn()
      navigate(nextPath(), true)
    } catch (err) {
      setError(errorMessage(err))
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
          <p className="muted">Sign in</p>
        </div>
        <form className="form" onSubmit={submit}>
          <Field label="Username" icon={UserRound} name="username" autoComplete="username" value={username}
            onChange={(e) => setUsername(e.target.value)} autoFocus required />
          <Field label="Password" icon={Lock} name="password" type="password" autoComplete="current-password" value={password}
            onChange={(e) => setPassword(e.target.value)} required />
          <ErrorMessage message={error} />
          <button type="submit" className="button primary block" disabled={busy}>
            <LogIn size={16} />{busy ? 'Signing in…' : 'Sign in'}
          </button>
        </form>
        <p className="auth-switch">
          No account yet? <Link to="/register">Register</Link>
        </p>
      </div>
    </main>
  )
}
