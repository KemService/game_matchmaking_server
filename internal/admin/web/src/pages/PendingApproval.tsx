import { useState } from 'react'
import { Clock, LogOut } from 'lucide-react'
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
    <main className="auth">
      <div className="panel center">
        <span className="logo warn"><Clock size={24} /></span>
        <h2>Your account is awaiting approval</h2>
        <p className="muted">
          Account <strong>{user.username}</strong> must be approved by root before you can use the admin console.
        </p>
        <ErrorMessage message={error} />
        <button type="button" className="button" onClick={logout} disabled={busy}>
          <LogOut size={16} />{busy ? 'Signing out…' : 'Sign out'}
        </button>
      </div>
    </main>
  )
}
