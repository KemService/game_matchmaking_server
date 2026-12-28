import { useCallback, useState } from 'react'
import { Ban, Check, Clock, Power, Users, X } from 'lucide-react'
import { api, errorMessage } from '../api/client'
import type { AdminUser } from '../api/types'
import { isRoot, useCurrentUser } from '../auth'
import { ConfirmDialog, ErrorMessage, StatusBadge, SuccessMessage, formatTime } from '../components/Feedback'
import { FilterButtons, SelectFilter, useFilters } from '../components/filters'
import { Drawer, Facts, Identity, PageHeader, Row, Table } from '../components/ui'
import { InfiniteFooter, useInfinite } from '../components/useInfinite'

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
  if (isRoot(current)) return <AccountList pendingOnly={pendingOnly} />
  return (
    <>
      <PageHeader icon={pendingOnly ? Clock : Users} title={pendingOnly ? 'Pending Approvals' : 'Accounts'} />
      <ErrorMessage message="You do not have access to this page. Only root can manage accounts." />
    </>
  )
}

function AccountList({ pendingOnly }: { pendingOnly: boolean }) {
  const filters = useFilters()
  const accounts = useInfinite(
    useCallback((page: number) => api.listAdminUsers({ ...filters.params, ...(pendingOnly ? { status: 'pending' } : {}), page }),
      [filters.params, pendingOnly]),
    (user: AdminUser) => user.id,
  )
  const [notice, setNotice] = useState('')
  const [selected, setSelected] = useState<AdminUser>()
  const [action, setAction] = useState<PendingAction | null>(null)
  const [busy, setBusy] = useState(false)
  const [actionError, setActionError] = useState('')
  const user = accounts.items.find((item) => item.id === selected?.id) ?? selected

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
      // Tài khoản bị từ chối không còn nữa; các thao tác khác giữ drawer mở với dữ liệu mới.
      if (action.kind === 'reject' || action.kind === 'approve') setSelected(undefined)
      accounts.reload()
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
    <>
      <PageHeader icon={pendingOnly ? Clock : Users} title={pendingOnly ? 'Pending Approvals' : 'Accounts'}>
        {!pendingOnly && (
          <FilterButtons filters={filters}>
            {(draft) => (
              <SelectFilter draft={draft} name="status" label="Status" options={[['active', 'Active'], ['disabled', 'Disabled']]} />
            )}
          </FilterButtons>
        )}
      </PageHeader>
      <SuccessMessage message={notice} />

      <Table head={['User', 'Email', 'Role', ...(pendingOnly ? [] : ['Permission']), 'Status']}>
        {accounts.items.map((item) => (
          <Row key={item.id} onOpen={() => setSelected(item)}>
            <td><Identity name={item.username} sub={item.display_name} /></td>
            <td>{item.email || '—'}</td>
            <td>{roleLabel(item.role)}</td>
            {!pendingOnly && <td>{permissionLabel(item)}</td>}
            <td><StatusBadge status={item.status} /></td>
          </Row>
        ))}
      </Table>
      <InfiniteFooter list={accounts}
        empty={filters.active ? 'No accounts match these filters.' : pendingOnly ? 'No accounts awaiting approval.' : 'No accounts yet.'} />

      {user && (
        <Drawer title={<><Identity large name={user.username} sub={user.display_name} /><StatusBadge status={user.status} /></>}
          onClose={() => setSelected(undefined)}>
          <Facts items={[
            ['Email', user.email || '—'],
            ['Role', roleLabel(user.role)],
            ['Permission', permissionLabel(user)],
            ['Created', formatTime(user.created_at)],
            ['Last sign-in', formatTime(user.last_login_at)],
          ]} />
          {pendingOnly ? (
            <div className="actions">
              <button type="button" className="button primary" onClick={() => open({ kind: 'approve', user })}>
                <Check size={16} />Approve
              </button>
              <button type="button" className="button danger" onClick={() => open({ kind: 'reject', user })}>
                <X size={16} />Reject
              </button>
            </div>
          ) : user.role !== 'super_admin' && (
            <div className="form">
              <label>
                Permission
                <select value={user.can_write ? 'write' : 'read'} aria-label={`Permission for ${user.username}`}
                  onChange={(e) => open({ kind: 'permissions', user, canWrite: e.target.value === 'write' })}>
                  <option value="read">Read</option>
                  <option value="write">Read + Write</option>
                </select>
              </label>
              <div>
                {user.status === 'active' && (
                  <button type="button" className="button danger" onClick={() => open({ kind: 'disable', user })}>
                    <Ban size={16} />Disable
                  </button>
                )}
                {user.status === 'disabled' && (
                  <button type="button" className="button" onClick={() => open({ kind: 'enable', user })}>
                    <Power size={16} />Enable
                  </button>
                )}
              </div>
            </div>
          )}
        </Drawer>
      )}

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
    </>
  )
}
