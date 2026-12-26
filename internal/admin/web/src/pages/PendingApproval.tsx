import { useState } from 'react'
import { api, errorMessage } from '../api/client'
import type { AdminUser } from '../api/types'
import { ErrorMessage } from '../components/Feedback'
import { navigate } from '../router'

export function PendingApproval({ user, onLoggedOut }: { user: AdminUser; onLoggedOut: () => void }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function logout() {
    setBusy(true)
    setError('')
    try {
      await api.logout()
      onLoggedOut()
      navigate('/login', true)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="login-page">
      <div className="login-card pending-card">
        <h1>Your account is awaiting approval</h1>
        <p className="muted">
          Account <strong>{user.username}</strong> must be approved by root before you can use the admin console.
        </p>
        <ErrorMessage message={error} />
        <button type="button" className="btn btn-block" onClick={logout} disabled={busy}>
          {busy ? 'Signing out…' : 'Sign out'}
        </button>
      </div>
    </div>
  )
}
