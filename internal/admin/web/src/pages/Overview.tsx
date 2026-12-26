import { useEffect, useState } from 'react'
import { Clock, Gamepad2, LayoutDashboard, Server, Settings2, Swords, TriangleAlert, Users, type LucideIcon } from 'lucide-react'
import { api, errorMessage } from '../api/client'
import type { Overview as OverviewData } from '../api/types'
import { ErrorMessage, StatusBadge, formatDurationSince, formatTime } from '../components/Feedback'
import { Drawer, EmptyState, Facts, Loading, PageHeader, Row, Table } from '../components/ui'
import { Link, navigate } from '../router'

type Selected = { kind: 'queue' | 'cooldown' | 'unresponsive'; id: string }

const queueID = (q: OverviewData['queues'][number]) => `${q.game_id}|${q.mode}|${q.region}`

const REFRESH_MS = 5000
const statuses = ['online', 'offline']

export function Overview() {
  const [data, setData] = useState<OverviewData | null>(null)
  const [error, setError] = useState('')
  const [selected, setSelected] = useState<Selected>()

  useEffect(() => {
    let stopped = false
    const controller = new AbortController()

    async function load() {
      try {
        const result = await api.overview(controller.signal)
        if (!stopped) {
          setData(result)
          setError('')
        }
      } catch (err) {
        if (stopped || (err instanceof DOMException && err.name === 'AbortError')) return
        setError(errorMessage(err))
      }
    }

    void load()
    const timer = window.setInterval(() => void load(), REFRESH_MS)
    return () => {
      stopped = true
      controller.abort()
      window.clearInterval(timer)
    }
  }, [])

  return (
    <>
      <PageHeader icon={LayoutDashboard} title="Overview">
        {data && <span className="muted">Updated at {formatTime(data.generated_at)} · refreshes every 5s</span>}
      </PageHeader>
      <ErrorMessage message={error} />
      {!data ? (
        !error && <Loading />
      ) : (
        <>
          <div className="stats">
            <Stat icon={Users} label="Players queued" value={data.queued_players_total} />
            <Stat icon={Swords} label="Matches created" value={data.matches_created_total} />
            <Stat icon={Server} label="Servers" value={data.servers.total} />
            <Stat icon={Clock} label="Servers in cooldown" value={data.servers.in_cooldown}
              tone={data.servers.in_cooldown > 0 ? 'warn' : undefined} />
            <Stat icon={TriangleAlert} label="Unresponsive servers" value={data.servers.in_unresponsive}
              tone={data.servers.in_unresponsive > 0 ? 'danger' : undefined} />
            <Stat icon={Gamepad2} label="Games" value={data.games.total}
              note={`${data.games.enabled} enabled · ${data.games.disabled} disabled`} />
          </div>

          <section className="panel section">
            <h2>Servers by status</h2>
            <div className="actions">
              {statuses.map((status) => (
                <div key={status} className="row">
                  <StatusBadge status={status} />
                  <strong>{data.servers.by_status?.[status] ?? 0}</strong>
                </div>
              ))}
            </div>
          </section>

          <section className="section">
            <h2>Queues by game / mode / region</h2>
            {data.queues.length === 0 ? <EmptyState>No players are waiting</EmptyState> : (
              <Table head={['Game', 'Mode', 'Region', 'Players queued']}>
                {data.queues.map((q) => (
                  <Row key={queueID(q)} onOpen={() => setSelected({ kind: 'queue', id: queueID(q) })}>
                    <td><strong>{q.game_id}</strong></td>
                    <td>{q.mode}</td>
                    <td>{q.region}</td>
                    <td>{q.queued_players}</td>
                  </Row>
                ))}
              </Table>
            )}
          </section>

          <section className="section">
            <h2>Servers in cooldown</h2>
            {data.cooldown_servers.length === 0 ? <EmptyState>No servers in cooldown</EmptyState> : (
              <Table head={['Server', 'Game', 'Cooldown until']}>
                {data.cooldown_servers.map((s) => (
                  <Row key={s.server_id} onOpen={() => setSelected({ kind: 'cooldown', id: s.server_id })}>
                    <td><code>{s.server_id}</code></td>
                    <td>{s.game_id}</td>
                    <td>{formatTime(s.cooldown_until)}</td>
                  </Row>
                ))}
              </Table>
            )}
          </section>

          <section className="section">
            <div className="section-header">
              <h2>Unresponsive servers</h2>
              {data.servers.in_unresponsive > 0 && (
                <Link to="/servers?unresponsive=true" className="button">
                  View all on Game Servers
                </Link>
              )}
            </div>
            {data.unresponsive_servers.length === 0 ? <EmptyState>No unresponsive servers</EmptyState> : (
              <Table head={['Server', 'Game', 'Status', 'Unresponsive for']}>
                {data.unresponsive_servers.map((s) => (
                  <Row key={s.server_id} onOpen={() => setSelected({ kind: 'unresponsive', id: s.server_id })}>
                    <td><code>{s.server_id}</code></td>
                    <td>{s.game_id}</td>
                    <td><StatusBadge status={s.is_online ? 'online' : 'offline'} /></td>
                    <td>{formatDurationSince(s.unresponsive_since)}</td>
                  </Row>
                ))}
              </Table>
            )}
          </section>

          {selected && <OverviewDrawer data={data} selected={selected} onClose={() => setSelected(undefined)} />}
        </>
      )}
    </>
  )
}

// Đọc lại từ dữ liệu mới nhất nên drawer tự cập nhật; mục đã hết thì drawer báo.
function OverviewDrawer({ data, selected, onClose }: { data: OverviewData; selected: Selected; onClose: () => void }) {
  const { kind, id } = selected
  let body = <p className="muted">This entry is no longer listed.</p>
  if (kind === 'queue') {
    const q = data.queues.find((item) => queueID(item) === id)
    if (q) body = <Facts items={[
      ['Game', <Link to={`/games/${encodeURIComponent(q.game_id)}`}>{q.game_id}</Link>],
      ['Mode', q.mode],
      ['Region', q.region],
      ['Players queued', q.queued_players],
      ['Longest wait (seconds)', q.oldest_wait_sec],
    ]} />
  } else if (kind === 'cooldown') {
    const s = data.cooldown_servers.find((item) => item.server_id === id)
    if (s) body = <Facts items={[
      ['Server ID', s.server_id],
      ['Game', s.game_id],
      ['Cooldown until', formatTime(s.cooldown_until)],
    ]} />
  } else {
    const s = data.unresponsive_servers.find((item) => item.server_id === id)
    if (s) body = (
      <>
        <Facts items={[
          ['Server ID', s.server_id],
          ['Game', s.game_id],
          ['Status', <StatusBadge status={s.is_online ? 'online' : 'offline'} />],
          ['Unresponsive for', formatDurationSince(s.unresponsive_since)],
          ['Unresponsive since', formatTime(s.unresponsive_since)],
        ]} />
        <button type="button" className="button primary"
          onClick={() => navigate(`/servers?unresponsive=true&server_id=${encodeURIComponent(s.server_id)}`)}>
          <Settings2 size={16} />Manage
        </button>
      </>
    )
  }
  return <Drawer title={<strong>{kind === 'queue' ? 'Queue' : id}</strong>} onClose={onClose}>{body}</Drawer>
}

function Stat({ icon: Icon, label, value, note, tone }: {
  icon: LucideIcon
  label: string
  value: number
  note?: string
  tone?: 'warn' | 'danger'
}) {
  return (
    <div className={tone ? `stat stat-${tone}` : 'stat'}>
      <span className="stat-label"><Icon size={16} />{label}</span>
      <span className="stat-value">{value}</span>
      {note && <span className="muted small">{note}</span>}
    </div>
  )
}
