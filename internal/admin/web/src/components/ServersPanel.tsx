import { configChanges } from './configChanges'
import { useCallback, useEffect, useState, useRef } from 'react'
import { MapPin, Play, Radio, RotateCcw, Server, ShieldCheck, SlidersHorizontal, Square, Trash2, Gamepad2 } from 'lucide-react'
import { api, ApiError, errorMessage } from '../api/client'
import type { GameServer, HealthResult } from '../api/types'
import { useCanWrite } from '../auth'
import { usePingCooldown } from '../pingCooldown'
import { capacity } from './monitoringState'
import { ErrorMessage, StatusBadge, SuccessMessage, formatDurationSince, formatTime } from './Feedback'
import { FilterButtons, SelectFilter, TextFilter, useFilters } from './filters'
import { Drawer, Facts, Identity, Modal, PageHeader, Row, Switch, Table } from './ui'
import { InfiniteFooter, useInfinite } from './useInfinite'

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
    <dl className="facts">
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
    <Modal title={<strong>Game config · {id}</strong>} onClose={() => { if (!saving) close() }} wide>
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
        <button type="button" className="button" disabled={saving} onClick={close}>Close</button>
        <button type="button" className="button primary" disabled={!original || saving} onClick={save}>
          {saving ? 'Saving…' : 'Save configuration'}
        </button>
      </div>
    </Modal>
  )
}
const labels = { start:'Start', stop:'Stop', reset:'Reset', delete:'Delete server', approve:'Approve', revoke:'Revoke approval', drain:'Pause new matches', resume:'Resume new matches' }
const icons = { start: Play, stop: Square, reset: RotateCcw }
type Action = keyof typeof labels
type Pending = { server: GameServer; action: Action; warning?: string; counts?: string }
type SinglePing = { id: string; pending: boolean; health?: HealthResult; error?: string }
const cooldown = (s:GameServer) => s.in_cooldown ? formatTime(s.cooldown_until) : '—'

const badges = (s: GameServer) => (
  <span className="row">
    <StatusBadge status={s.is_online ? 'online' : 'offline'} />
    {s.verification_pending && <StatusBadge status="verification_pending" />}
    {s.in_cooldown && <StatusBadge status="cooldown" />}
    {s.unresponsive && <StatusBadge status="unresponsive" />}
  </span>
)

export function ServersPanel({
  fixedGameID,
  heading,
  initialUnresponsive = '',
  initialServerID = '',
}: {
  fixedGameID?: string
  /** Page title; inside a game tab the panel only shows the filter buttons. */
  heading?: string
  initialUnresponsive?: string
  initialServerID?: string
}) {
  const canWrite = useCanWrite()
  const pingCooldown = usePingCooldown()
  const filters = useFilters({ unresponsive: initialUnresponsive })
  const servers = useInfinite(
    useCallback((page: number) => api.listServers({ ...filters.params, ...(fixedGameID ? { game_id: fixedGameID } : {}), page }),
      [filters.params, fixedGameID]),
    (server: GameServer) => server.server_id,
  )
  const [selected, setSelected] = useState<GameServer>()
  const [configID, setConfigID] = useState<string | null>(null)
  const [ping, setPing] = useState<SinglePing>()
  const sequence = useRef(0)
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<{ id: string; message: string }>()
  const [pending, confirm] = useState<Pending>()
  const current = servers.items.find((s) => s.server_id === selected?.server_id) ?? selected

  // Deep link ?server_id= mở drawer một lần khi server đó đã được tải.
  const deepLinked = useRef(false)
  useEffect(() => {
    if (deepLinked.current || !initialServerID) return
    const found = servers.items.find((s) => s.server_id === initialServerID)
    if (!found) return
    deepLinked.current = true
    setSelected(found)
  }, [servers.items, initialServerID])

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
      // The server has already saved the result, even if the dialog was closed meanwhile.
      servers.reload()
      if (ticket !== sequence.current) return
      setPing({ id, pending: false, health })
    } catch (err) {
      pingCooldown.syncError(err)
      if (ticket === sequence.current) setPing(previous => ({
        id, pending: false, health: previous?.health, error: errorMessage(err),
      }))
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
          setSelected(undefined)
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
      servers.reload()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'SERVER_BUSY' && err.details) {
        const d = err.details
        confirm({server, action, counts:String(d.confirmation), warning:
          `${d.active_matches} matches, ${d.player_count} players and ${d.bot_count} bots are still active. This command may interrupt them.`})
      } else {
        confirm(undefined)
        setProblem({ id, message: errorMessage(err) })
        servers.reload()
      }
    } finally { setBusy(false) }
  }

  function ask(server: GameServer, action: Action) {
    setProblem(undefined)
    confirm({ server, action })
  }

  const wait = pingCooldown.remaining
  const loading = servers.loading

  const pingButton = (id: string) => (
    <button type="button" className="button small" aria-label={`Ping ${id}`} disabled={wait > 0} onClick={() => runPing(id)}>
      <Radio size={14} />{wait > 0 ? `Wait ${wait}s` : 'Ping'}
    </button>
  )

  const filterButtons = (
    <FilterButtons filters={filters}>
      {(draft) => (
        <>
          {!fixedGameID && <TextFilter draft={draft} name="game_id" label="Game ID" icon={Gamepad2} />}
          <TextFilter draft={draft} name="region" label="Region" icon={MapPin} />
          <SelectFilter draft={draft} name="status" label="Status" options={[
            ['verification_pending', 'Verification pending'], ['online', 'Online'], ['offline', 'Offline']]} />
          <SelectFilter draft={draft} name="unresponsive" label="Unresponsive" options={[
            ['true', 'Only unresponsive'], ['false', 'Not unresponsive']]} />
        </>
      )}
    </FilterButtons>
  )

  return (
    <section>
      {heading
        ? <PageHeader icon={Server} title={heading}>{filterButtons}</PageHeader>
        : <div className="section-header"><h2>Servers</h2><div className="actions">{filterButtons}</div></div>}

      <Table head={['Server', 'Game', 'Region', 'Status', '']}>
        {servers.items.map((s) => (
          <Row key={s.server_id} onOpen={() => { setProblem(undefined); setSelected(s) }}>
            <td><Identity icon={Server} name={s.server_id}
              sub={s.unresponsive ? `Unresponsive for ${formatDurationSince(s.unresponsive_since)}` : undefined} /></td>
            <td>{s.game_name}</td>
            <td>{s.region}</td>
            <td>{badges(s)}</td>
            <td>{pingButton(s.server_id)}</td>
          </Row>
        ))}
      </Table>
      <InfiniteFooter list={servers} empty={filters.active ? 'No game servers match these filters.' : 'No game servers yet.'} />

      {current && (() => {
        const s = current
        const offline = s.is_online === false
        return (
          <Drawer title={<><strong className="mono">{s.server_id}</strong>{badges(s)}</>} onClose={() => setSelected(undefined)}>
            <div className="actions">{pingButton(s.server_id)}</div>
            {problem?.id === s.server_id && <ErrorMessage message={problem.message} />}
            <Facts items={[
              ['Game', s.game_name],
              ['Game ID', <code>{s.game_id}</code>],
              ['Region', s.region],
              ['Cooldown until', cooldown(s)],
              ['Unresponsive since', s.unresponsive ? formatTime(s.unresponsive_since) : '—'],
            ]} />
            {s.verification_pending
              ? <button type="button" className="button" disabled={!canWrite || loading} onClick={() => ask(s, 'approve')}>
                <ShieldCheck size={16} />Retry verification
              </button>
              : <Switch label="Server approved" checked={s.is_approved} disabled={!canWrite || loading}
                onChange={() => ask(s, s.is_approved ? 'revoke' : 'approve')} />}
            <div>
              <Switch label="Accept new matches" checked={!s.admission_paused} disabled={!canWrite || offline || loading}
                onChange={() => ask(s, s.admission_paused ? 'resume' : 'drain')} />
            </div>
            {!s.is_approved && <p className="muted">Not approved yet, so no matches are assigned to this server.</p>}
            {canWrite && <>
              <div className="actions danger-zone">
                <button type="button" className="button" disabled={offline || loading} onClick={() => setConfigID(s.server_id)}>
                  <SlidersHorizontal size={16} />Game config
                </button>
                {(['start','stop','reset'] as const).map(action => {
                  const Icon = icons[action]
                  return <button type="button" key={action} className="button" disabled={loading || !s[`${action}_url`] || (action==='start' ? !offline : offline)}
                    onClick={() => ask(s, action)}><Icon size={16} />{labels[action]}</button>
                })}
              </div>
              <p className="muted small">{offline ? 'The server must be online to edit config, accept matches, Stop or Reset.' : 'Start is only available while offline.'}</p>
              {(['start','stop','reset'] as const).map(a => !s[`${a}_url`] && <div className="muted small" key={a}>No URL configured for {labels[a]}.</div>)}
              <div className="actions actions-end danger-zone">
                <button type="button" className="button danger" onClick={() => ask(s, 'delete')}><Trash2 size={16} />Delete server</button>
              </div>
            </>}
          </Drawer>
        )
      })()}

      {ping && <Modal title={<strong>Ping · {ping.id}</strong>} onClose={closePing}>
        {ping.pending && <p role="status">Pinging…</p>}
        {ping.error && <ErrorMessage message={ping.error} />}
        {ping.health && <PingDetails health={ping.health} />}
        <div className="actions actions-end">
          <button type="button" className="button primary" disabled={ping.pending || wait > 0} onClick={() => runPing(ping.id)}>
            {wait > 0 ? `Ping again · Wait ${wait}s` : 'Ping again'}
          </button>
          <button type="button" className="button" onClick={closePing}>Close</button>
        </div>
      </Modal>}
      {configID && <ConfigEditor id={configID} close={() => setConfigID(null)} />}
      {pending && <Modal title={<strong>{labels[pending.action]} · {pending.server.server_id}</strong>} onClose={() => { if (!busy) confirm(undefined) }}>
        {pending.warning && <ErrorMessage message={pending.warning} />}
        <p>Confirm “{labels[pending.action]}” for <strong>{pending.server.server_id}</strong>?</p>
        <div className="actions actions-end">
          <button type="button" className="button" disabled={busy} onClick={() => confirm(undefined)}>Cancel</button>
          <button type="button" className={pending.action === 'delete' ? 'button danger' : 'button primary'} disabled={busy} onClick={execute}>
            {busy ? 'Working…' : pending.warning ? `${labels[pending.action]} anyway` : 'Confirm'}
          </button>
        </div>
      </Modal>}
    </section>
  )
}
