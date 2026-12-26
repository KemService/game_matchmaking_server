import { configChanges } from './configChanges'
import { useCallback, useEffect, useState, useRef, type FormEvent } from 'react'
import { api, ApiError, errorMessage } from '../api/client'
import type { GameServer, HealthResult } from '../api/types'
import { useCanWrite } from '../auth'
import { usePingCooldown } from '../pingCooldown'
import { capacity, initialMonitoringRows, monitoringStats } from './monitoringState'
import { CardList, Details, ExpandableCard } from './ExpandableCard'
import { ErrorMessage, Modal, Pagination, StatusBadge, SuccessMessage, formatDurationSince, formatTime } from './Feedback'

function Meter({ label, current, max }: { label: string; current?: number; max?: number }) {
  const percent = current != null && max ? Math.min(100, (current / max) * 100) : 0
  const tone = percent >= 90 ? ' meter-full' : percent >= 75 ? ' meter-warn' : ''
  return (
    <div className={`meter${tone}`}>
      <div className="meter-head"><span className="muted">{label}</span><span>{capacity(current, max)}</span></div>
      <div className="meter-track" aria-hidden="true"><div className="meter-fill" style={{ width: `${percent}%` }} /></div>
    </div>
  )
}

function Meters({ metrics }: { metrics: HealthResult['metrics'] }) {
  return <>
    <Meter label="Matches" current={metrics?.active_matches} max={metrics?.max_matches} />
    <Meter label="Players" current={metrics?.player_count} max={metrics?.max_players} />
    <Meter label="Bots" current={metrics?.bot_count} max={metrics?.max_bots} />
  </>
}

function PingDetails({ health }: { health: HealthResult }) {
  const metrics = health.metrics
  return <>
    <dl className="server-summary">
      <dt>Result</dt><dd className={health.ok ? 'text-ok' : 'text-error'}>{health.ok ? 'Success' : 'Failed'}</dd>
      <dt>Checked at</dt><dd>{formatTime(health.checked_at)}</dd>
      <dt>Latency</dt><dd>{health.ok ? `${health.latency_ms} ms` : '—'}</dd>
      <dt>HTTP status</dt><dd>{health.http_status ?? '—'}</dd>
      {!health.ok && <><dt>Error</dt><dd>{health.error || 'No valid response received'}</dd></>}
      <dt>Health status</dt><dd>{metrics?.status ?? '—'}</dd>
    </dl>
    <div className="ping-result"><Meters metrics={metrics} /></div>
  </>
}

function BulkResult({ row }: { row: GameServer }) {
  const health = row.last_health
  const metrics = health?.ok ? health.metrics : undefined
  return (
    <div className="ping-result">
      <div className="ping-result-head">
        <div>
          <strong className="mono">{row.server_id}</strong>
          <div className="muted small">{row.game_id} · {row.region}</div>
        </div>
        <span className={!health ? 'muted' : health.ok ? 'text-ok' : 'text-error'}>
          {!health ? 'No result' : health.ok ? `${metrics?.status ?? 'OK'} · ${health.latency_ms} ms` : 'Unreachable'}
        </span>
      </div>
      {metrics && <Meters metrics={metrics} />}
      {health && <div className="muted small">Checked {formatTime(health.checked_at)}{!health.ok && health.error ? ` · ${health.error}` : ''}</div>}
    </div>
  )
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
    <Modal title={`Game config · ${id}`} onClose={() => { if (!saving) close() }} wide>
      <p className="muted">Only changed top-level keys are sent. The game server decides when to apply them.</p>
      {original ? (
        <textarea className="mono config-editor" aria-label="Configuration JSON" wrap="off" spellCheck={false}
          value={text} disabled={saving} onChange={(e) => {
            setText(e.target.value)
            setError('')
            setSaved(false)
          }} />
      ) : !error && <p>Loading configuration…</p>}
      <ErrorMessage message={error} />
      {saved && <SuccessMessage message="The game server saved the configuration." />}
      <div className="actions actions-end">
        <button className="btn" disabled={saving} onClick={close}>Close</button>
        <button className="btn btn-primary" disabled={!original || saving} onClick={save}>
          {saving ? 'Saving…' : 'Save configuration'}
        </button>
      </div>
    </Modal>
  )
}
const statusOptions = ['online', 'offline']
const labels = { start:'Start', stop:'Stop', reset:'Reset', delete:'Delete server', approve:'Approve', revoke:'Revoke approval', drain:'Pause new matches', resume:'Resume new matches' }
type Action = keyof typeof labels
type Pending = { server: GameServer; action: Action; warning?: string; counts?: string }
type SinglePing = { id: string; pending: boolean; health?: HealthResult; error?: string }
type BulkPing = { page: number; targets: GameServer[]; rows: GameServer[]; pending: boolean; error?: string }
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
  const [ping, setPing] = useState<SinglePing>()
  const [bulk, setBulk] = useState<BulkPing>()
  const sequence = useRef(0)
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<{ id: string; message: string }>()
  const [pending, confirm] = useState<Pending>()
  const [reloadKey, setReloadKey] = useState(0)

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

  function applyFilters(event: FormEvent) {
    event.preventDefault()
    setPage(1)
    setApplied(filters)
  }

  function resetFilters() {
    const empty = { game_id: fixedGameID ?? '', region: '', status: '', unresponsive: '' }
    setFilters(empty)
    setApplied(empty)
    setPage(1)
  }

  function closePing() {
    sequence.current++
    setPing(undefined)
    setBulk(undefined)
  }

  async function runPing(id:string) {
    if (!pingCooldown.start()) return
    const ticket = ++sequence.current
    setPing(previous => ({ id, pending: true, health: previous?.id === id ? previous.health : undefined }))
    try {
      const {health} = await api.pingServer(id)
      // The server has already saved the result, even if the dialog was closed meanwhile.
      reload()
      if (ticket !== sequence.current) return
      setPing({ id, pending: false, health })
    } catch (err) {
      pingCooldown.syncError(err)
      if (ticket === sequence.current) setPing(previous => ({
        id, pending: false, health: previous?.health, error: errorMessage(err),
      }))
    }
  }

  async function runPingAll(targets: GameServer[], targetPage: number) {
    if (!targets.length || !pingCooldown.start()) return
    const ticket = ++sequence.current
    const empty = initialMonitoringRows(targets)
    setBulk({ page: targetPage, targets, rows: empty, pending: true })
    try {
      const result = await api.monitorServers(targets.map(s => s.server_id))
      reload()
      if (ticket !== sequence.current) return
      const updates = new Map(result.servers.map(s => [s.server_id, s]))
      setBulk({ page: targetPage, targets, rows: empty.map(row => ({ ...row, ...updates.get(row.server_id) })), pending: false })
    } catch (err) {
      pingCooldown.syncError(err)
      if (ticket === sequence.current) setBulk({
        page: targetPage, targets, rows: empty, pending: false, error: errorMessage(err),
      })
    }
  }

  async function execute() {
    if (!pending || busy) return
    const {server, action, counts} = pending
    const id = server.server_id
    setBusy(true)
    setProblem(undefined)
    try {
      switch(action) {
        case 'delete':
          await api.deleteServer(id)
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
        confirm({server, action, counts:String(d.confirmation), warning:
          `${d.active_matches} matches, ${d.player_count} players and ${d.bot_count} bots are still active. This command may interrupt them.`})
      } else {
        confirm(undefined)
        setProblem({ id, message: errorMessage(err) })
        reload()
      }
    } finally { setBusy(false) }
  }

  function ask(server: GameServer, action: Action) {
    setProblem(undefined)
    confirm({ server, action })
  }

  const wait = pingCooldown.remaining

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
          Status
          <select value={filters.status} onChange={(e) => setFilters({ ...filters, status: e.target.value })}>
            <option value="">All</option>
            <option value="verification_pending">Verification pending</option>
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
            <option value="">All</option>
            <option value="true">Only unresponsive</option>
            <option value="false">Not unresponsive</option>
          </select>
        </label>
        <button type="submit" className="btn">Filter</button>
        <button type="button" className="btn" onClick={resetFilters}>Clear filters</button>
        <button type="button" className="btn btn-primary" disabled={!data.items.length || loading || wait > 0}
          onClick={() => runPingAll(data.items, page)}>
          Ping All ({data.items.length}){wait > 0 ? ` · Wait ${wait}s` : ''}
        </button>
      </form>
      <ErrorMessage message={error} />
      <CardList empty={!data.items.length} loading={loading} emptyText="No game servers">
        {data.items.map(s => {
          const offline = s.is_online === false
          return <ExpandableCard
            key={s.server_id}
            name={s.server_id}
            title={<span className="mono">{s.server_id}</span>}
            badges={<>
              <StatusBadge status={s.is_online ? 'online' : 'offline'} />
              {s.verification_pending && <StatusBadge status="verification_pending" />}
              {s.in_cooldown && <StatusBadge status="cooldown" />}
              {s.unresponsive && <StatusBadge status="unresponsive" />}
            </>}
            tone={s.unresponsive ? 'danger' : s.in_cooldown ? 'warn' : undefined}
            defaultOpen={s.server_id === initialServerID}
            facts={[
              ['Game', s.game_name],
              ['Region', s.region],
              ...(s.unresponsive ? [['Unresponsive for', formatDurationSince(s.unresponsive_since)] as const] : []),
            ]}
            actions={<button type="button" className="btn btn-small" aria-label={`Ping ${s.server_id}`}
              disabled={wait > 0} onClick={() => runPing(s.server_id)}>
              {wait > 0 ? `Wait ${wait}s` : 'Ping'}
            </button>}
          >
            <Details items={[
              ['Game ID', <span className="mono">{s.game_id}</span>],
              ['Cooldown until', cooldown(s)],
              ['Unresponsive since', s.unresponsive ? formatTime(s.unresponsive_since) : '—'],
            ]} />
            <div>
              {problem?.id === s.server_id && <ErrorMessage message={problem.message} />}
              {s.verification_pending
                ? <button type="button" className="btn" disabled={!canWrite || loading} onClick={() => ask(s, 'approve')}>Retry verification</button>
                : <label className="server-toggle"><span>Server approved</span>
                  <input type="checkbox" role="switch" checked={s.is_approved} disabled={!canWrite || loading}
                    onChange={() => ask(s, s.is_approved ? 'revoke' : 'approve')} />
                </label>}
              <label className="server-toggle"><span>Accept new matches</span>
                <input type="checkbox" role="switch" checked={!s.admission_paused} disabled={!canWrite || offline || loading}
                  onChange={() => ask(s, s.admission_paused ? 'resume' : 'drain')} />
              </label>
              {!s.is_approved && <p className="muted">Not approved yet, so no matches are assigned to this server.</p>}
              {canWrite && <>
                <div className="server-actions">
                  <button type="button" className="btn" disabled={offline || loading} onClick={() => setConfigID(s.server_id)}>Game config</button>
                  {(['start','stop','reset'] as const).map(action =>
                    <button type="button" key={action} className="btn" disabled={loading || !s[`${action}_url`] || (action==='start' ? !offline : offline)}
                      onClick={() => ask(s, action)}>{labels[action]}</button>)}
                </div>
                <p className="muted small server-note">{offline ? 'The server must be online to edit config, accept matches, Stop or Reset.' : 'Start is only available while offline.'}</p>
                {(['start','stop','reset'] as const).map(a => !s[`${a}_url`] && <div className="muted small server-note" key={a}>No URL configured for {labels[a]}.</div>)}
                <div className="server-footer">
                  <button type="button" className="btn btn-danger" onClick={() => ask(s, 'delete')}>Delete server</button>
                </div>
              </>}
            </div>
          </ExpandableCard>
        })}
      </CardList>
      <Pagination page={page} pageSize={data.page_size} total={data.total} onChange={setPage} />
      {ping && <Modal title={`Ping · ${ping.id}`} onClose={closePing}>
        {ping.pending && <p role="status">Pinging…</p>}
        {ping.error && <ErrorMessage message={ping.error} />}
        {ping.health && <PingDetails health={ping.health} />}
        <div className="actions actions-end">
          <button type="button" className="btn btn-primary" disabled={ping.pending || wait > 0} onClick={() => runPing(ping.id)}>
            {wait > 0 ? `Ping again · Wait ${wait}s` : 'Ping again'}
          </button>
          <button type="button" className="btn" onClick={closePing}>Close</button>
        </div>
      </Modal>}
      {bulk && <Modal title={`Ping All · page ${bulk.page}`} onClose={closePing} wide>
        {bulk.pending && <p role="status">Pinging {bulk.targets.length} servers…</p>}
        {bulk.error && <ErrorMessage message={'No Ping result was received. ' + bulk.error} />}
        {!bulk.pending && <>
          <div className="stats">{monitoringStats(bulk.rows).map(([label, value]) => <div className="stat" key={label}>
            <div className="stat-label">{label}</div><div className="stat-value">{value}</div>
          </div>)}</div>
          <p className="muted small">Totals cover reachable servers on this page only.</p>
          {bulk.rows.map(row => <BulkResult key={row.server_id} row={row} />)}
        </>}
        <div className="actions actions-end">
          <button type="button" className="btn btn-primary" disabled={bulk.pending || wait > 0} onClick={() => runPingAll(bulk.targets, bulk.page)}>
            {wait > 0 ? `Ping again · Wait ${wait}s` : 'Ping again'}
          </button>
          <button type="button" className="btn" onClick={closePing}>Close</button>
        </div>
      </Modal>}
      {configID && <ConfigEditor id={configID} close={() => setConfigID(null)} />}
      {pending && <Modal title={`${labels[pending.action]} · ${pending.server.server_id}`} onClose={() => { if (!busy) confirm(undefined) }}>
        {pending.warning && <ErrorMessage message={pending.warning} />}
        <p>Confirm “{labels[pending.action]}” for <strong>{pending.server.server_id}</strong>?</p>
        <div className="actions actions-end">
          <button type="button" className="btn" disabled={busy} onClick={() => confirm(undefined)}>Cancel</button>
          <button type="button" className={pending.action === 'delete' ? 'btn btn-danger' : 'btn btn-primary'} disabled={busy} onClick={execute}>
            {busy ? 'Working…' : pending.warning ? `${labels[pending.action]} anyway` : 'Confirm'}
          </button>
        </div>
      </Modal>}
    </section>
  )
}
