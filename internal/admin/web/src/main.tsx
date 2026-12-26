import { StrictMode, useCallback, useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { api } from './api/client'
import type { AdminUser } from './api/types'
import { CurrentUserContext } from './auth'
import { Layout } from './components/Layout'
import { AdminUsers } from './pages/AdminUsers'
import { AuditLogs } from './pages/AuditLogs'
import { ChangePassword } from './pages/ChangePassword'
import { GameDetail } from './pages/GameDetail'
import { Games } from './pages/Games'
import { Login } from './pages/Login'
import { Overview } from './pages/Overview'
import { PendingApproval } from './pages/PendingApproval'
import { Profile } from './pages/Profile'
import { Register } from './pages/Register'
import { Servers } from './pages/Servers'
import { navigate, useLocation } from './router'
import './styles.css'

function decodeParam(value: string): string {
  try {
    return decodeURIComponent(value)
  } catch {
    return value
  }
}

function routeContent(path: string, onProfileSaved: () => void) {
  if (path === '/') return <Overview />
  if (path === '/games') return <Games />
  const detail = path.match(/^\/games\/([^/]+)\/?$/)
  if (detail) {
    const gameId = decodeParam(detail[1])
    return <GameDetail key={gameId} gameId={gameId} />
  }
  if (path === '/servers' || path === '/monitoring') return <Servers />
  if (path === '/audit-logs') return <AuditLogs />
  if (path === '/admin-users') return <AdminUsers pendingOnly={false} />
  if (path === '/admin-users/pending') return <AdminUsers pendingOnly />
  if (path === '/account/profile') return <Profile onSaved={onProfileSaved} />
  if (path === '/account/password') return <ChangePassword />
  return (
    <div>
      <h1>Page not found</h1>
      <p>
        <a href="/">Back to Overview</a>
      </p>
    </div>
  )
}

type AuthState = { status: 'loading' } | { status: 'anonymous' } | { status: 'authenticated'; user: AdminUser }

function App() {
  const location = useLocation()
  const path = location.split('?')[0].replace(/\/+$/, '') || '/'
  const [auth, setAuth] = useState<AuthState>({ status: 'loading' })
  const [checkKey, setCheckKey] = useState(0)
  const isPublic = path === '/login' || path === '/register'

  const refreshUser = useCallback(() => setCheckKey((k) => k + 1), [])

  // The Monitoring page was merged into Game Servers; keep old bookmarks working.
  useEffect(() => {
    if (path === '/monitoring') navigate('/servers', true)
  }, [path])

  useEffect(() => {
    let cancelled = false
    if (isPublic) {
      setAuth({ status: 'anonymous' })
      return
    }
    api
      .me()
      .then((user) => {
        if (!cancelled) setAuth({ status: 'authenticated', user })
      })
      .catch(() => {
        if (cancelled) return
        setAuth({ status: 'anonymous' })
        if (window.location.pathname !== '/login') navigate('/login', true)
      })
    return () => {
      cancelled = true
    }
  }, [path, checkKey, isPublic])

  if (path === '/login') {
    return <Login onLoggedIn={refreshUser} />
  }
  if (path === '/register') {
    return <Register onRegistered={refreshUser} />
  }
  if (auth.status === 'loading') {
    return <div className="center-page muted">Loading…</div>
  }
  if (auth.status === 'anonymous') {
    return <div className="center-page muted">Redirecting to sign in…</div>
  }
  if (auth.user.status === 'pending') {
    return (
      <PendingApproval
        user={auth.user}
        onLoggedOut={() => setAuth({ status: 'anonymous' })}
      />
    )
  }
  return (
    <CurrentUserContext.Provider value={auth.user}>
      <Layout user={auth.user} path={path}>
        {routeContent(path, refreshUser)}
      </Layout>
    </CurrentUserContext.Provider>
  )
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
