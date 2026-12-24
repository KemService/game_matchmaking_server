import { useCallback, useEffect, useState } from 'react'
import { api, errorMessage } from '../api/client'
import type { AdminUser } from '../api/types'
import { isRoot, useCurrentUser } from '../auth'
import { ConfirmDialog, ErrorMessage, Pagination, StatusBadge, SuccessMessage, formatTime } from '../components/Feedback'

const PAGE_SIZE = 20

function roleLabel(role: string): string {
  return role === 'super_admin' ? 'Root' : 'Admin'
}

function permissionLabel(user: AdminUser): string {
  if (user.role === 'super_admin' || user.can_write) return 'Read + Write'
  if (user.can_read) return 'Read'
  return 'Không có quyền'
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
        <h1>{pendingOnly ? 'Tài khoản chờ duyệt' : 'Danh sách tài khoản'}</h1>
        <div className="alert alert-error" role="alert">
          Bạn không có quyền truy cập trang này. Chỉ root được quản lý tài khoản.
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
          setNotice(`Đã duyệt tài khoản ${action.user.username}. Tài khoản có quyền Read.`)
          break
        case 'reject':
          await api.rejectAdminUser(action.user.id)
          setNotice(`Đã từ chối và xóa tài khoản ${action.user.username}.`)
          break
        case 'disable':
          await api.disableAdminUser(action.user.id)
          setNotice(`Đã disable tài khoản ${action.user.username}.`)
          break
        case 'enable':
          await api.enableAdminUser(action.user.id)
          setNotice(`Đã bật lại tài khoản ${action.user.username}.`)
          break
        case 'permissions':
          await api.updateAdminPermissions(action.user.id, true, action.canWrite)
          setNotice(`Đã cập nhật quyền của tài khoản ${action.user.username}.`)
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
        return 'Duyệt tài khoản'
      case 'reject':
        return 'Từ chối tài khoản'
      case 'disable':
        return 'Disable tài khoản'
      case 'enable':
        return 'Bật lại tài khoản'
      default:
        return 'Đổi quyền'
    }
  }

  function dialogMessage() {
    if (!action) return null
    const name = <strong>{action.user.username}</strong>
    switch (action.kind) {
      case 'approve':
        return <>Duyệt tài khoản {name}? Tài khoản sẽ có quyền Read.</>
      case 'reject':
        return <>Từ chối tài khoản {name}? Tài khoản sẽ bị xóa và không thể khôi phục.</>
      case 'disable':
        return <>Disable tài khoản {name}? Tài khoản sẽ bị đăng xuất và không thể đăng nhập.</>
      case 'enable':
        return <>Bật lại tài khoản {name}?</>
      case 'permissions':
        return (
          <>
            Đổi quyền của {name} thành <strong>{action.canWrite ? 'Read + Write' : 'Read'}</strong>?
          </>
        )
    }
  }

  return (
    <div>
      <div className="page-header">
        <h1>{pendingOnly ? 'Tài khoản chờ duyệt' : 'Danh sách tài khoản'}</h1>
      </div>

      {!pendingOnly && (
        <div className="filters">
          <label>
            Trạng thái
            <select
              value={status}
              onChange={(e) => {
                setPage(1)
                setStatus(e.target.value)
              }}
            >
              <option value="">Tất cả</option>
              <option value="active">Đang hoạt động</option>
              <option value="disabled">Đã disable</option>
            </select>
          </label>
        </div>
      )}

      <ErrorMessage message={error} />
      <SuccessMessage message={notice} />

      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Tên đăng nhập</th>
              <th>Vai trò</th>
              <th>Trạng thái</th>
              {!pendingOnly && <th>Quyền</th>}
              <th>Ngày tạo</th>
              <th>Đăng nhập gần nhất</th>
              <th>Thao tác</th>
            </tr>
          </thead>
          <tbody>
            {items.length === 0 && (
              <tr>
                <td colSpan={pendingOnly ? 6 : 7} className="empty">
                  {loading ? 'Đang tải…' : pendingOnly ? 'Không có tài khoản chờ duyệt' : 'Không có tài khoản'}
                </td>
              </tr>
            )}
            {items.map((user) => {
              const root = user.role === 'super_admin'
              return (
                <tr key={user.id} className={user.status === 'disabled' ? 'row-muted' : ''}>
                  <td>
                    <strong>{user.username}</strong>
                  </td>
                  <td>{roleLabel(user.role)}</td>
                  <td>
                    <StatusBadge status={user.status === 'active' ? 'active' : user.status} />
                  </td>
                  {!pendingOnly && (
                    <td>
                      {root ? (
                        permissionLabel(user)
                      ) : (
                        <select
                          className="select-small"
                          value={user.can_write ? 'write' : 'read'}
                          aria-label={`Quyền của ${user.username}`}
                          onChange={(e) => open({ kind: 'permissions', user, canWrite: e.target.value === 'write' })}
                        >
                          <option value="read">Read</option>
                          <option value="write">Read + Write</option>
                        </select>
                      )}
                    </td>
                  )}
                  <td>{formatTime(user.created_at)}</td>
                  <td>{formatTime(user.last_login_at)}</td>
                  <td>
                    <div className="row-actions">
                      {pendingOnly && (
                        <>
                          <button type="button" className="btn btn-small btn-primary" onClick={() => open({ kind: 'approve', user })}>
                            Duyệt
                          </button>
                          <button
                            type="button"
                            className="btn btn-small btn-danger-outline"
                            onClick={() => open({ kind: 'reject', user })}
                          >
                            Từ chối
                          </button>
                        </>
                      )}
                      {!pendingOnly && root && <span className="muted">—</span>}
                      {!pendingOnly && !root && user.status === 'active' && (
                        <button
                          type="button"
                          className="btn btn-small btn-danger-outline"
                          onClick={() => open({ kind: 'disable', user })}
                        >
                          Disable
                        </button>
                      )}
                      {!pendingOnly && !root && user.status === 'disabled' && (
                        <button type="button" className="btn btn-small" onClick={() => open({ kind: 'enable', user })}>
                          Bật lại
                        </button>
                      )}
                    </div>
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
      <Pagination page={page} pageSize={pageSize} total={total} onChange={setPage} />

      {action && (
        <ConfirmDialog
          title={dialogTitle()}
          message={dialogMessage()}
          confirmLabel={action.kind === 'reject' ? 'Từ chối và xóa' : 'Xác nhận'}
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
