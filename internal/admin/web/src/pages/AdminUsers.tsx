import { useCallback, useEffect, useState } from 'react'
import { api, errorMessage } from '../api/client'
import type { AdminUser } from '../api/types'
import { isRoot, useCurrentUser } from '../auth'
import { CardList, Details, ExpandableCard } from '../components/ExpandableCard'
import { ConfirmDialog, ErrorMessage, Pagination, StatusBadge, SuccessMessage, formatTime } from '../components/Feedback'

const PAGE_SIZE = 20

function roleLabel(role: string): string {
  return role === 'super_admin' ? 'Root' : 'Admin'
}

function permissionLabel(user: AdminUser): string {
  if (user.role === 'super_admin' || user.can_write) return 'Read + Write'
  if (user.can_read) return 'Read'
  return 'No access'
}

type PendingAction =
  | { kind: 'approve' | 'reject' | 'disable' | 'enable'; user: AdminUser }
  | { kind: 'permissions'; user: AdminUser; canWrite: boolean }

export function AdminUsers({ pendingOnly }: { pendingOnly: boolean }) {
  const current = useCurrentUser()
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState('')
  const [items, setItems] = useState<AdminUser[]>([])
  const [total, setTotal] = useState(0)
  const [pageSize, setPageSize] = useState(PAGE_SIZE)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [reloadKey, setReloadKey] = useState(0)
  const [action, setAction] = useState<PendingAction | null>(null)
  const [busy, setBusy] = useState(false)
  const [actionError, setActionError] = useState('')

  const reload = useCallback(() => setReloadKey((k) => k + 1), [])

  useEffect(() => {
    if (!isRoot(current)) return
    let cancelled = false
    setLoading(true)
    api
      .listAdminUsers({
        status: pendingOnly ? 'pending' : status || undefined,
        page,
        page_size: PAGE_SIZE,
      })
      .then((result) => {
        if (cancelled) return
        setItems(result.items ?? [])
        setTotal(result.total)
        setPageSize(result.page_size || PAGE_SIZE)
        setError('')
      })
      .catch((err) => {
        if (!cancelled) setError(errorMessage(err))
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [current, pendingOnly, status, page, reloadKey])

  if (!isRoot(current)) {
    return (
      <div>
        <h1>{pendingOnly ? 'Pending Approvals' : 'Accounts'}</h1>
        <div className="alert alert-error" role="alert">
          You do not have access to this page. Only root can manage accounts.
        </div>
      </div>
    )
  }

  function open(next: PendingAction) {
    setActionError('')
    setAction(next)
  }

  async function runAction() {
    if (!action) return
    setBusy(true)
    setActionError('')
    try {
      switch (action.kind) {
        case 'approve':
          await api.approveAdminUser(action.user.id)
          setNotice(`Approved ${action.user.username}. The account has Read permission.`)
          break
        case 'reject':
          await api.rejectAdminUser(action.user.id)
          setNotice(`Rejected and deleted ${action.user.username}.`)
          break
        case 'disable':
          await api.disableAdminUser(action.user.id)
          setNotice(`Disabled ${action.user.username}.`)
          break
        case 'enable':
          await api.enableAdminUser(action.user.id)
          setNotice(`Enabled ${action.user.username}.`)
          break
        case 'permissions':
          await api.updateAdminPermissions(action.user.id, true, action.canWrite)
          setNotice(`Updated permissions for ${action.user.username}.`)
          break
      }
      setAction(null)
      if (items.length === 1 && page > 1 && (action.kind === 'reject' || action.kind === 'approve')) {
        setPage(page - 1)
      } else {
        reload()
      }
    } catch (err) {
      setActionError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  function dialogTitle(): string {
    switch (action?.kind) {
      case 'approve':
        return 'Approve account'
      case 'reject':
        return 'Reject account'
      case 'disable':
        return 'Disable account'
      case 'enable':
        return 'Enable account'
      default:
        return 'Change permission'
    }
  }

  function dialogMessage() {
    if (!action) return null
    const name = <strong>{action.user.username}</strong>
    switch (action.kind) {
      case 'approve':
        return <>Approve {name}? The account will get Read permission.</>
      case 'reject':
        return <>Reject {name}? The account will be deleted and cannot be restored.</>
      case 'disable':
        return <>Disable {name}? The account will be signed out and cannot sign in.</>
      case 'enable':
        return <>Enable {name}?</>
      case 'permissions':
        return (
          <>
            Change permission of {name} to <strong>{action.canWrite ? 'Read + Write' : 'Read'}</strong>?
          </>
        )
    }
  }

  return (
    <div>
      <div className="page-header">
        <h1>{pendingOnly ? 'Pending Approvals' : 'Accounts'}</h1>
      </div>

      {!pendingOnly && (
        <div className="filters">
          <label>
            Status
            <select
              value={status}
              onChange={(e) => {
                setPage(1)
                setStatus(e.target.value)
              }}
            >
              <option value="">All</option>
              <option value="active">Active</option>
              <option value="disabled">Disabled</option>
            </select>
          </label>
        </div>
      )}

      <ErrorMessage message={error} />
      <SuccessMessage message={notice} />

      <CardList empty={items.length === 0} loading={loading} emptyText={pendingOnly ? 'No accounts awaiting approval' : 'No accounts'}>
        {items.map((user) => {
          const root = user.role === 'super_admin'
          return (
            <ExpandableCard
              key={user.id}
              name={user.username}
              title={user.username}
              tone={user.status === 'disabled' ? 'muted' : undefined}
              badges={<StatusBadge status={user.status} />}
              facts={[['Display name', user.display_name || '—'], ['Email', user.email || '—'], ['Role', roleLabel(user.role)], ...(pendingOnly ? [] : [['Permission', permissionLabel(user)] as const])]}
              actions={(pendingOnly || !root) && (
                <>
                  {pendingOnly && (
                    <>
                      <button type="button" className="btn btn-small btn-primary" onClick={() => open({ kind: 'approve', user })}>
                        Approve
                      </button>
                      <button type="button" className="btn btn-small btn-danger-outline" onClick={() => open({ kind: 'reject', user })}>
                        Reject
                      </button>
                    </>
                  )}
                  {!pendingOnly && user.status === 'active' && (
                    <button type="button" className="btn btn-small btn-danger-outline" onClick={() => open({ kind: 'disable', user })}>
                      Disable
                    </button>
                  )}
                  {!pendingOnly && user.status === 'disabled' && (
                    <button type="button" className="btn btn-small" onClick={() => open({ kind: 'enable', user })}>
                      Enable
                    </button>
                  )}
                </>
              )}
            >
              {!pendingOnly && !root && (
                <label className="permission-field">
                  Permission
                  <select
                    value={user.can_write ? 'write' : 'read'}
                    aria-label={`Permission for ${user.username}`}
                    onChange={(e) => open({ kind: 'permissions', user, canWrite: e.target.value === 'write' })}
                  >
                    <option value="read">Read</option>
                    <option value="write">Read + Write</option>
                  </select>
                </label>
              )}
              <Details items={[
                ['Created', formatTime(user.created_at)],
                ['Last sign-in', formatTime(user.last_login_at)],
              ]} />
            </ExpandableCard>
          )
        })}
      </CardList>
      <Pagination page={page} pageSize={pageSize} total={total} onChange={setPage} />

      {action && (
        <ConfirmDialog
          title={dialogTitle()}
          message={dialogMessage()}
          confirmLabel={action.kind === 'reject' ? 'Reject and delete' : 'Confirm'}
          danger={action.kind === 'reject' || action.kind === 'disable'}
          busy={busy}
          error={actionError}
          onConfirm={runAction}
          onCancel={() => setAction(null)}
        />
      )}
    </div>
  )
}
