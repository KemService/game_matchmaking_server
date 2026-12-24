import { useState, type FormEvent } from 'react'
import { api, errorMessage } from '../api/client'
import { ErrorMessage, SuccessMessage } from '../components/Feedback'

export function ChangePassword() {
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState('')
  const [success, setSuccess] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setError('')
    setSuccess('')
    const length = Array.from(next).length
    if (length < 8 || length > 128) {
      setError('Mật khẩu mới phải dài từ 8 đến 128 ký tự')
      return
    }
    if (next !== confirm) {
      setError('Xác nhận mật khẩu mới không khớp')
      return
    }
    setBusy(true)
    try {
      await api.changePassword(current, next)
      setCurrent('')
      setNext('')
      setConfirm('')
      setSuccess('Đã đổi mật khẩu. Các phiên đăng nhập khác của tài khoản đã bị đăng xuất.')
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div>
      <div className="page-header">
        <h1>Đổi mật khẩu</h1>
      </div>
      <form className="card form form-narrow" onSubmit={submit}>
        <label>
          Mật khẩu hiện tại
          <input type="password" autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} required />
        </label>
        <label>
          Mật khẩu mới
          <input type="password" autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} required />
          <span className="muted small">Từ 8 đến 128 ký tự</span>
        </label>
        <label>
          Nhập lại mật khẩu mới
          <input type="password" autoComplete="new-password" value={confirm} onChange={(e) => setConfirm(e.target.value)} required />
        </label>
        <ErrorMessage message={error} />
        <SuccessMessage message={success} />
        <div className="actions">
          <button type="submit" className="btn btn-primary" disabled={busy}>
            {busy ? 'Đang lưu…' : 'Đổi mật khẩu'}
          </button>
        </div>
      </form>
    </div>
  )
}
