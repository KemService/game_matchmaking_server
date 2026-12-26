import { Fragment, useEffect, useRef, useState, type ReactNode } from 'react'
import { api, errorMessage } from '../api/client'
import type { AdminUser } from '../api/types'
import { isRoot } from '../auth'
import { Link, navigate } from '../router'
import { ErrorMessage } from './Feedback'
import { Icon, type IconName } from './Icons'

type Item = { to: string; label: string; icon: IconName }

const operations: Item[] = [
  { to: '/', label: 'Overview', icon: 'overview' },
  { to: '/games', label: 'Games', icon: 'games' },
  { to: '/servers', label: 'Game Servers', icon: 'servers' },
  { to: '/audit-logs', label: 'Audit Log', icon: 'audit' },
]

const administration: Item[] = [
  { to: '/admin-users', label: 'Accounts', icon: 'users' },
  { to: '/admin-users/pending', label: 'Pending Approvals', icon: 'pending' },
]

const account: Item[] = [
  { to: '/account/profile', label: 'Profile', icon: 'profile' },
  { to: '/account/password', label: 'Change Password', icon: 'password' },
]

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
  const [open, setOpen] = useState(false)

  // The drawer only exists on narrow screens; leaving it open would keep the page inert.
  useEffect(() => {
    if (!open) return
    const wide = window.matchMedia('(min-width: 901px)')
    const close = () => { if (wide.matches) setOpen(false) }
    close()
    wide.addEventListener('change', close)
    return () => wide.removeEventListener('change', close)
  }, [open])
  const sidebar = useRef<HTMLElement>(null)
  const menuButton = useRef<HTMLButtonElement>(null)
  const groups = [
    { title: 'Operations', items: operations },
    ...(isRoot(user) ? [{ title: 'Administration', items: administration }] : []),
    { title: 'Account', items: account },
  ]

  useEffect(() => setOpen(false), [path])

  useEffect(() => {
    if (!open) return
    const button = menuButton.current
    sidebar.current?.querySelector('a')?.focus()
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false)
    }
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('keydown', onKey)
      button?.focus()
    }
  }, [open])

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
      <header className="topbar" inert={open}>
        <button ref={menuButton} type="button" className="btn btn-link" aria-label="Open menu" aria-expanded={open}
          onClick={() => setOpen(true)}>
          <Icon name="menu" size={22} />
        </button>
        Matchmaking Admin
      </header>
      {open && <button type="button" className="nav-backdrop" aria-label="Close menu" onClick={() => setOpen(false)} />}
      <aside ref={sidebar} className={open ? 'sidebar open' : 'sidebar'}>
        <div className="brand"><Icon name="servers" size={20} />Matchmaking Admin</div>
        <nav onClick={() => setOpen(false)}>
          {groups.map((group) => (
            <Fragment key={group.title}>
              <div className="nav-group">{group.title}</div>
              {group.items.map((item) => (
                <Link key={item.to} to={item.to} className={isActive(path, item.to) ? 'nav-link active' : 'nav-link'}>
                  <Icon name={item.icon} />
                  {item.label}
                </Link>
              ))}
            </Fragment>
          ))}
        </nav>
        <div className="sidebar-footer">
          <div className="user">
            <strong>{user.display_name || user.username}</strong>
            <span className="muted">{roleLabel(user)}</span>
          </div>
          <button type="button" className="btn" onClick={logout} disabled={loggingOut}>
            {loggingOut ? 'Signing out…' : 'Sign out'}
          </button>
          <ErrorMessage message={error} />
        </div>
      </aside>
      <main className="content" inert={open} tabIndex={-1}>{children}</main>
    </div>
  )
}
