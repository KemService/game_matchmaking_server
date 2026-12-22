import { useState, type ReactNode } from 'react'
import { api, errorMessage } from '../api/client'
import type { AdminUser } from '../api/types'
import { isRoot } from '../auth'
import { Link, navigate } from '../router'
import { ErrorMessage } from './Feedback'

const menu = [
  { to: '/', label: 'Tổng quan' },
  { to: '/games', label: 'Game' },
  { to: '/servers', label: 'Máy chủ game' },
  { to: '/monitoring', label: 'Giám sát' },
  { to: '/audit-logs', label: 'Audit Log' },
]

const rootMenu = [
  { to: '/admin-users', label: 'Danh sách tài khoản' },
  { to: '/admin-users/pending', label: 'Tài khoản chờ duyệt' },
]

const accountMenu = [{ to: '/account/password', label: 'Đổi mật khẩu' }]

function isActive(path: string, to: string): boolean {
  if (to === '/') return path === '/'
  if (to === '/games') return path === '/games' || path.startsWith('/games/')
  if (to === '/admin-users') return path === '/admin-users'
  return path === to
}

function roleLabel(user: AdminUser): string {
  if (isRoot(user)) return 'Root · Read + Write'
  return user.can_write ? 'Admin · Read + Write' : 'Admin · Read'
}

export function Layout({ user, path, children }: { user: AdminUser; path: string; children: ReactNode }) {
  const [loggingOut, setLoggingOut] = useState(false)
  const [error, setError] = useState('')
  const items = [...menu, ...(isRoot(user) ? rootMenu : []), ...accountMenu]

  async function logout() {
    setLoggingOut(true)
    setError('')
    try {
      await api.logout()
      navigate('/login', true)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setLoggingOut(false)
    }
  }

  return (
    <div className="app">
      <aside className="sidebar">
        <div className="brand">Matchmaking Admin</div>
        <nav>
          {items.map((item) => (
            <Link key={item.to} to={item.to} className={isActive(path, item.to) ? 'nav-link active' : 'nav-link'}>
              {item.label}
            </Link>
          ))}
        </nav>
        <div className="sidebar-footer">
          <div className="user">
            <strong>{user.username}</strong>
            <span className="muted">{roleLabel(user)}</span>
          </div>
          <button type="button" className="btn" onClick={logout} disabled={loggingOut}>
            {loggingOut ? 'Đang đăng xuất…' : 'Đăng xuất'}
          </button>
          <ErrorMessage message={error} />
        </div>
      </aside>
      <main className="content">{children}</main>
    </div>
  )
}
