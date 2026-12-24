import { useState, type FormEvent } from 'react'
import { api, ApiError, errorMessage } from '../api/client'
import { ErrorMessage } from '../components/Feedback'
import { Link, navigate } from '../router'

const usernamePattern = /^[a-zA-Z0-9._-]{3,64}$/

export function Register({ onRegistered }: { onRegistered: () => void }) {
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setError('')
    const name = username.trim()
    if (!usernamePattern.test(name)) {
      setError('Tên đăng nhập dài 3–64 ký tự, chỉ gồm chữ, số, dấu chấm, gạch dưới hoặc gạch ngang')
      return
    }
    const length = Array.from(password).length
    if (length < 8 || length > 128) {
      setError('Mật khẩu phải dài từ 8 đến 128 ký tự')
      return
    }
    if (password !== confirm) {
      setError('Xác nhận mật khẩu không khớp')
      return
    }
    setBusy(true)
    try {
      await api.register(name, password)
      onRegistered()
      navigate('/', true)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'CONFLICT') {
        setError('Tên đăng nhập đã được sử dụng')
      } else {
        setError(errorMessage(err))
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="login-page">
      <form className="login-card" onSubmit={submit}>
        <h1>Đăng ký tài khoản quản trị</h1>
        <p className="muted small">Tài khoản mới cần root duyệt trước khi sử dụng.</p>
        <label>
          Tên đăng nhập
          <input
            name="username"
            autoComplete="username"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            autoFocus
            required
          />
        </label>
        <label>
          Mật khẩu
          <input
            name="password"
            type="password"
            autoComplete="new-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
          />
          <span className="muted small">Từ 8 đến 128 ký tự</span>
        </label>
        <label>
          Nhập lại mật khẩu
          <input
            name="confirm"
            type="password"
            autoComplete="new-password"
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
            required
          />
        </label>
        <ErrorMessage message={error} />
        <button type="submit" className="btn btn-primary btn-block" disabled={busy}>
          {busy ? 'Đang đăng ký…' : 'Đăng ký'}
        </button>
        <p className="auth-switch">
          Đã có tài khoản? <Link to="/login">Đăng nhập</Link>
        </p>
      </form>
    </div>
  )
}
