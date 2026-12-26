import { useEffect, useState } from 'react'
import { ChevronRight, Eye, LogOut, Server, type LucideIcon } from 'lucide-react'
import { api, errorMessage } from '../api/client'
import type { AdminUser } from '../api/types'
import { isRoot } from '../auth'
import { Link, navigate } from '../router'
import { Avatar, Notice } from './ui'

export type NavGroup = {
  label: string
  icon: LucideIcon
  items: { to: string; label: string; icon: LucideIcon }[]
}

const storageKey = 'sidebar.closed'

function readClosed(): string[] {
  try {
    const value = JSON.parse(localStorage.getItem(storageKey) ?? '[]')
    return Array.isArray(value) ? value : []
  } catch {
    return []
  }
}

function roleLabel(user: AdminUser): string {
  if (isRoot(user)) return 'Root · Read + Write'
  return user.can_write ? 'Admin · Read + Write' : 'Admin · Read'
}

export function Sidebar({ groups, current, user }: { groups: NavGroup[]; current: string; user: AdminUser }) {
  const [closed, setClosed] = useState(readClosed)
  const [loggingOut, setLoggingOut] = useState(false)
  const [error, setError] = useState('')
  const activeGroup = groups.find((g) => g.items.some((i) => i.to === current))?.label

  useEffect(() => localStorage.setItem(storageKey, JSON.stringify(closed)), [closed])
  // Vào trang bằng URL thì mở nhóm chứa nó.
  useEffect(() => setClosed((c) => c.filter((label) => label !== activeGroup)), [current, activeGroup])

  const toggle = (label: string) =>
    setClosed((c) => (c.includes(label) ? c.filter((l) => l !== label) : [...c, label]))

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

  const name = user.display_name || user.username

  return (
    <aside className="sidebar">
      <div className="brand">
        <span className="logo"><Server size={20} /></span>
        <strong>Matchmaking Admin</strong>
      </div>
      <nav>
        {groups.map(({ label, icon: GroupIcon, items }) => {
          const open = !closed.includes(label)
          return (
            <div key={label} className={open ? 'nav-group open' : 'nav-group'}>
              <button type="button" className="group-head" aria-expanded={open} onClick={() => toggle(label)}>
                <GroupIcon size={16} />
                <span>{label}</span>
                <ChevronRight size={14} className="chevron" />
              </button>
              <div className="group-items">
                {items.map(({ to, label: text, icon: Icon }) => (
                  <Link key={to} to={to} title={text} aria-current={to === current ? 'page' : undefined}>
                    <Icon size={18} />
                    <span>{text}</span>
                  </Link>
                ))}
              </div>
            </div>
          )
        })}
      </nav>
      <div className="sidebar-user">
        {!isRoot(user) && !user.can_write && (
          <span className="read-only" title="Read-only access"><Eye size={14} /><span>Read-only</span></span>
        )}
        {error && <Notice tone="bad">{error}</Notice>}
        <div className="user-row">
          <Link to="/account/profile" title={`${name} (${roleLabel(user)})`}>
            <Avatar name={name} />
            <span className="user-name">{name}<span className="muted small">{roleLabel(user)}</span></span>
          </Link>
          <button type="button" className="icon-button" aria-label="Sign out" title="Sign out" disabled={loggingOut} onClick={logout}>
            <LogOut size={18} />
          </button>
        </div>
      </div>
    </aside>
  )
}
