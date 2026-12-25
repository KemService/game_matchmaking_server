import { configChanges } from './configChanges'
import { useCallback, useEffect, useState, useRef, type FormEvent } from 'react'
import { api, ApiError, errorMessage } from '../api/client'
import type { GameServer, HealthResult } from '../api/types'
import { useCanWrite } from '../auth'
import { usePingCooldown } from '../pingCooldown'
import { capacity } from '../pages/monitoringState'
import { ErrorMessage, Modal, Pagination, StatusBadge, SuccessMessage, formatDurationSince, formatTime } from './Feedback'

function PingDetails({ health }: { health: HealthResult }) {
  const metrics = health.metrics
  return <>
    <dl className="server-summary">
      <dt>Kết quả</dt><dd className={health.ok ? 'text-ok' : 'text-error'}>{health.ok ? 'Thành công' : 'Thất bại'}</dd>
      <dt>Thời điểm kiểm tra</dt><dd>{formatTime(health.checked_at)}</dd>
      <dt>Độ trễ</dt><dd>{health.ok ? `${health.latency_ms} ms` : '—'}</dd>
      <dt>Mã HTTP</dt><dd>{health.http_status ?? '—'}</dd>
      {!health.ok && <><dt>Lỗi</dt><dd>{health.error || 'Không nhận được phản hồi hợp lệ'}</dd></>}
    </dl>
    <dl className="server-summary">
      <dt>Trạng thái Health</dt><dd>{metrics?.status ?? '—'}</dd>
      <dt>Trận</dt><dd>{capacity(metrics?.active_matches, metrics?.max_matches)}</dd>
      <dt>Người chơi</dt><dd>{capacity(metrics?.player_count, metrics?.max_players)}</dd>
      <dt>Bot</dt><dd>{capacity(metrics?.bot_count, metrics?.max_bots)}</dd>
    </dl>
  </>
}

const PAGE_SIZE = 20

function ConfigEditor({ id, close }: { id: string; close: () => void }) {
  const [original, setOriginal] = useState<Record<string, unknown> | null>(null)
  const [text, setText] = useState('')
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [saved, setSaved] = useState(false)

  useEffect(() => {
    const controller = new AbortController()
    api.getServerConfig(id, controller.signal).then((data) => {
      if (controller.signal.aborted) return
      setOriginal(data)
      setText(JSON.stringify(data, null, 2))
    }).catch((err) => {
      if (!controller.signal.aborted) setError(errorMessage(err))
    })
    return () => controller.abort()
  }, [id])

  async function save() {
    if (!original || saving) return
    setError('')
    setSaved(false)
    try {
      const changes = configChanges(original, text)
      if (typeof changes === 'string') return setError(changes)
      setSaving(true)
      const { config: data } = await api.patchServerConfig(id, changes)
      setOriginal(data)
      setText(JSON.stringify(data, null, 2))
      setSaved(true)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Modal title={`Cấu hình game · ${id}`} onClose={() => { if (!saving) close() }} wide>
      <p className="muted">Chỉ gửi các khóa cấp cao có thay đổi. Game server quyết định thời điểm áp dụng.</p>
      {original ? (
        <textarea className="mono" aria-label="Cấu hình JSON" rows={16} spellCheck={false}
          value={text} disabled={saving} onChange={(e) => {
            setText(e.target.value)
            setError('')
            setSaved(false)
          }} />
      ) : !error && <p>Đang tải cấu hình…</p>}
      <ErrorMessage message={error} />
      {saved && <SuccessMessage message="Game server đã lưu cấu hình." />}
      <div className="actions actions-end">
        <button className="btn" disabled={saving} onClick={close}>Đóng</button>
        <button className="btn btn-primary" disabled={!original || saving} onClick={save}>
          {saving ? 'Đang lưu…' : 'Lưu cấu hình'}
        </button>
      </div>
    </Modal>
  )
}
const statusOptions = ['online', 'offline']
const labels = { start:'Start', stop:'Stop', reset:'Reset', delete:'Xóa server', approve:'Phê duyệt', revoke:'Thu hồi phê duyệt', drain:'Tạm dừng nhận trận', resume:'Tiếp tục nhận trận' }
type Action = keyof typeof labels
const cooldown = (s:GameServer) => s.in_cooldown ? formatTime(s.cooldown_until) : '—'

export function ServersPanel({
  fixedGameID,
  showGameFilter = true,
  initialUnresponsive = '',
  initialServerID = '',
}: {
  fixedGameID?: string
  showGameFilter?: boolean
  initialUnresponsive?: string
  initialServerID?: string
}) {
  const canWrite = useCanWrite()
  const pingCooldown = usePingCooldown()
  const [configID, setConfigID] = useState<string | null>(null)
  const [filters, setFilters] = useState({ game_id: fixedGameID ?? '', region: '', status: '', unresponsive: initialUnresponsive })
  const [applied, setApplied] = useState(filters)
  const [page, setPage] = useState(1)
  const [data, setData] = useState<{ items: GameServer[]; total: number; page_size: number }>({
    items: [],
    total: 0,
    page_size: PAGE_SIZE,
  })
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [selected, select] = useState<string>()
  const [ping, setPing] = useState<{ id: string; pending: boolean; health?: HealthResult; error?: string }>()
  const sequence = useRef(0)
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState('')
  const [pending, confirm] = useState<{action:Action; warning?:string; counts?:string}>()
  const server = data.items.find(s => s.server_id === selected)
  const [reloadKey, setReloadKey] = useState(0)
  const openedDeepLink = useRef(false)

  const reload = useCallback(() => setReloadKey((k) => k + 1), [])

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    api
      .listServers({
        game_id: fixedGameID ?? applied.game_id.trim(),
        region: applied.region.trim(),
        status: applied.status,
        unresponsive: applied.unresponsive,
        page,
        page_size: PAGE_SIZE,
      })
      .then((result) => {
        if (cancelled) return
        setData({ items: result.items ?? [], total: result.total, page_size: result.page_size || PAGE_SIZE })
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
  }, [applied, page, fixedGameID, reloadKey])

  useEffect(() => {
    if (openedDeepLink.current || !initialServerID || loading) return
    if (data.items.some((s) => s.server_id === initialServerID)) {
      select(initialServerID)
      openedDeepLink.current = true
    }
  }, [data.items, initialServerID, loading])

  function applyFilters(event: FormEvent) {
    event.preventDefault()
    setPage(1)
    setApplied(filters)
  }

  function closePing() {
    sequence.current++
    setPing(undefined)
  }

  async function runPing(id:string) {
    if (!pingCooldown.start()) return
    const ticket = ++sequence.current
    setPing(previous => ({ id, pending: true, health: previous?.id === id ? previous.health : undefined }))
    try {
      const {health} = await api.pingServer(id)
      if (ticket !== sequence.current) return
      setPing({ id, pending: false, health })
      reload()
    } catch (err) {
      pingCooldown.syncError(err)
      if (ticket === sequence.current) setPing(previous => ({
        id, pending: false, health: previous?.health, error: errorMessage(err),
      }))
    }
  }

  async function execute() {
    if (!server || !pending || busy) return
    const {action, counts} = pending
    const id = server.server_id
    setBusy(true)
    setProblem('')
    try {
      switch(action) {
        case 'delete':
          await api.deleteServer(id)
          select(undefined)
          break
        case 'approve': case 'revoke':
          await api.approveServer(id, action === 'approve')
          break
        case 'drain': case 'resume':
          await api.changeAdmission(id, action)
          break
        default:
          await api.lifecycle(id,action,counts)
          break
      }
      confirm(undefined)
      reload()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'SERVER_BUSY' && err.details) {
        const d = err.details
        confirm({action, counts:String(d.confirmation), warning:
          `Còn ${d.active_matches} trận, ${d.player_count} người chơi và ${d.bot_count} bot. Lệnh này có thể làm gián đoạn trận đấu.`})
      } else {
        confirm(undefined)
        setProblem(errorMessage(err))
        reload()
      }
    } finally { setBusy(false) }
  }

  const offline = server?.is_online === false
  function closeManager() {
    if (busy) return
    if (pending) confirm(undefined)
    else select(undefined)
  }

  return (
    <section>
      <form className="filters" onSubmit={applyFilters}>
        {showGameFilter && !fixedGameID && (
          <label>
            Game ID
            <input value={filters.game_id} onChange={(e) => setFilters({ ...filters, game_id: e.target.value })} />
          </label>
        )}
        <label>
          Region
          <input value={filters.region} onChange={(e) => setFilters({ ...filters, region: e.target.value })} />
        </label>
        <label>
          Trạng thái
          <select value={filters.status} onChange={(e) => setFilters({ ...filters, status: e.target.value })}>
            <option value="">Tất cả</option>
            <option value="verification_pending">Chờ xác thực</option>
            {statusOptions.map((s) => (
              <option key={s} value={s}>
                {s}
              </option>
            ))}
          </select>
        </label>
        <label>
          Unresponsive
          <select value={filters.unresponsive} onChange={(e) => setFilters({ ...filters, unresponsive: e.target.value })}>
            <option value="">Tất cả</option>
            <option value="true">Chỉ unresponsive</option>
            <option value="false">Không unresponsive</option>
          </select>
        </label>
        <button type="submit" className="btn">Lọc</button>
      </form>
      <ErrorMessage message={error} />
      <div className="table-wrap">
        <table>
          <thead><tr>{['Server_Id','Game','game_id','Region','Trạng thái','Thời lượng unresponsive','Cooldown','Thao tác'].map(h => <th key={h}>{h}</th>)}</tr></thead>
          <tbody>
            {!data.items.length && <tr><td colSpan={8} className="empty">{loading ? 'Đang tải…' : 'Không có máy chủ nào'}</td></tr>}
            {data.items.map(s => <tr key={s.server_id}>
              <td className="mono">{s.server_id}</td><td>{s.game_name}</td><td>{s.game_id}</td><td>{s.region}</td>
              <td>{s.verification_pending ? "Chờ xác thực" : <StatusBadge status={s.is_online ? "online" : "offline"} />}</td>
              <td>{s.unresponsive ? formatDurationSince(s.unresponsive_since) : '—'}</td>
              <td>{cooldown(s)}</td>
              <td><div className="actions">
                {canWrite && <button className="btn btn-small" disabled={pingCooldown.remaining > 0 || (ping?.pending && ping.id === s.server_id)} onClick={()=>runPing(s.server_id)}>
                  {pingCooldown.remaining > 0 ? `Chờ ${pingCooldown.remaining}s` : 'Ping'}
                </button>}
                <button className="btn btn-small btn-primary" onClick={()=>{select(s.server_id); setProblem(''); confirm(undefined)}}>Manager</button>
              </div></td>
            </tr>)}
          </tbody>
        </table>
      </div>
      <Pagination page={page} pageSize={data.page_size} total={data.total} onChange={setPage} />
      {ping && <Modal title={`Ping · ${ping.id}`} onClose={closePing}>
        {ping.pending && <p role="status">Đang ping…</p>}
        {ping.error && <ErrorMessage message={ping.error} />}
        {ping.health && <PingDetails health={ping.health} />}
        <div className="actions actions-end">
          <button className="btn btn-primary" disabled={ping.pending || pingCooldown.remaining > 0} onClick={()=>runPing(ping.id)}>
            {pingCooldown.remaining > 0 ? `Ping lại · Chờ ${pingCooldown.remaining}s` : 'Ping lại'}
          </button>
          <button className="btn" onClick={closePing}>Đóng</button>
        </div>
      </Modal>}
      {configID && <ConfigEditor id={configID} close={()=>setConfigID(null)}/>}
      {server && !configID && <Modal title={`${pending ? labels[pending.action] : 'Manager'} · ${server.server_id}`} onClose={closeManager}>
        {pending ? <>
          {pending.warning && <ErrorMessage message={pending.warning}/>}
          <p>Xác nhận {labels[pending.action]} cho <strong>{server.server_id}</strong>?</p>
          <div className="actions actions-end">
            <button className="btn" disabled={busy} onClick={closeManager}>Hủy</button>
            <button className="btn btn-primary" disabled={busy} onClick={execute}>{busy ? 'Đang xử lý…' : pending.warning ? 'Vẫn ' + labels[pending.action] : 'Xác nhận'}</button>
          </div>
        </> : <>
          <dl className="server-summary">
            <dt>Game</dt><dd>{server.game_name}</dd>
            <dt>Region</dt><dd>{server.region}</dd>
            <dt>Không phản hồi</dt><dd>{server.unresponsive ? "Có" : "Không"}</dd>
            <dt>Thời lượng unresponsive</dt><dd>{server.unresponsive ? formatDurationSince(server.unresponsive_since) : '—'}</dd>
            <dt>Unresponsive từ lúc</dt><dd>{server.unresponsive ? formatTime(server.unresponsive_since) : '—'}</dd>
            <dt>Trạng thái</dt><dd><StatusBadge status={server.is_online ? "online" : "offline"}/></dd>
            <dt>Cooldown</dt><dd>{cooldown(server)}</dd>
          </dl>
          <ErrorMessage message={problem}/>
          {server.verification_pending
            ? <button className="btn" disabled={!canWrite || loading} onClick={()=>confirm({action:'approve'})}>Thử lại xác thực</button>
            : <label className="server-toggle">Phê duyệt server
            <input type="checkbox" role="switch" checked={server.is_approved} disabled={!canWrite || loading}
              onChange={()=>confirm({action:server.is_approved?'revoke':'approve'})}/>
          </label>}

          <label className="server-toggle">Nhận trận mới
            <input type="checkbox" role="switch" checked={!server.admission_paused} disabled={!canWrite || offline || loading}
              onChange={()=>confirm({action:server.admission_paused?'resume':'drain'})}/>
          </label>
          {!server.is_approved && <p className="muted">Chưa phê duyệt, máy chủ chưa được phân trận.</p>}
          {canWrite && <>
            <div className="server-actions">
              <button className="btn" disabled={offline || loading} onClick={()=>setConfigID(server.server_id)}>Cấu hình game</button>
              {(['start','stop','reset'] as const).map(action =>
                <button key={action} className="btn" disabled={loading || !server[`${action}_url`] || (action==='start' ? !offline : offline)}
                  onClick={()=>confirm({action})}>{labels[action]}</button>)}
            </div>
            <p className="muted small">{offline ? 'Cần Online để chỉnh cấu hình, nhận trận, Stop hoặc Reset.' : 'Chỉ Start được khi Offline.'}</p>
            {(['start','stop','reset'] as const).map(a=>!server[`${a}_url`] && <div className="muted small" key={a}>Chưa cấu hình URL cho {labels[a]}.</div>)}
          </>}
          <div className="server-footer">
            {canWrite && <button className="btn btn-danger" onClick={()=>confirm({action:'delete'})}>Xóa server</button>}
            <button className="btn" onClick={closeManager}>Đóng</button>
          </div>
        </>}
      </Modal>}
    </section>
  )
}
