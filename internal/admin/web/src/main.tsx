import { StrictMode, useCallback, useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import {
  Boxes, Clock, Plug, Gamepad2, KeyRound, LayoutDashboard, ScrollText, Server, Settings, UserCog, UserRound, Users,
} from 'lucide-react'
import { api } from './api/client'
import type { AdminUser } from './api/types'
import { CurrentUserContext, isRoot } from './auth'
import { Sidebar, type NavGroup } from './components/Sidebar'
import { Loading } from './components/ui'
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
import { UserService } from './pages/UserService'
import { Link, navigate, useLocation } from './router'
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
  if (path === '/user-service') return <UserService />
  if (path === '/admin-users') return <AdminUsers key="all" pendingOnly={false} />
  if (path === '/admin-users/pending') return <AdminUsers key="pending" pendingOnly />
  if (path === '/account/profile') return <Profile onSaved={onProfileSaved} />
  if (path === '/account/password') return <ChangePassword />
  return (
    <div>
      <h1>Page not found</h1>
      <p>
        <Link to="/">Back to Overview</Link>
      </p>
    </div>
  )
}

// Menu chỉ để tiện dùng; quyền thật do API kiểm tra.
function navGroups(user: AdminUser): NavGroup[] {
  return [
    {
      label: 'Operations', icon: Boxes, items: [
        { to: '/', label: 'Overview', icon: LayoutDashboard },
        { to: '/games', label: 'Games', icon: Gamepad2 },
        { to: '/servers', label: 'Game Servers', icon: Server },
        { to: '/audit-logs', label: 'Audit Log', icon: ScrollText },
        { to: '/user-service', label: 'User Service', icon: Plug },
      ],
    },
    ...(isRoot(user) ? [{
      label: 'Administration', icon: Settings, items: [
        { to: '/admin-users', label: 'Accounts', icon: Users },
        { to: '/admin-users/pending', label: 'Pending Approvals', icon: Clock },
      ],
    }] : []),
    {
      label: 'My account', icon: UserCog, items: [
        { to: '/account/profile', label: 'Profile', icon: UserRound },
        { to: '/account/password', label: 'Change Password', icon: KeyRound },
      ],
    },
  ]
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
    return <main className="auth"><Loading /></main>
  }
  if (auth.status === 'anonymous') {
    return <main className="auth muted">Redirecting to sign in…</main>
  }
  if (auth.user.status === 'pending') {
    return (
      <PendingApproval
        user={auth.user}
        onLoggedOut={() => setAuth({ status: 'anonymous' })}
      />
    )
  }
  const groups = navGroups(auth.user)
  const items = groups.flatMap((g) => g.items.map((i) => i.to))
  const current = path.startsWith('/games/') ? '/games' : items.includes(path) ? path : ''
  return (
    <CurrentUserContext.Provider value={auth.user}>
      <div className="layout">
        <Sidebar groups={groups} current={current} user={auth.user} />
        <main className="content">{routeContent(path, refreshUser)}</main>
      </div>
    </CurrentUserContext.Provider>
  )
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
