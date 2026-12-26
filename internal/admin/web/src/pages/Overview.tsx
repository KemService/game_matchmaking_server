import { useEffect, useState } from 'react'
import { api, errorMessage } from '../api/client'
import type { Overview as OverviewData } from '../api/types'
import { ErrorMessage, StatusBadge, formatDurationSince, formatTime } from '../components/Feedback'
import { CardList, Details, ExpandableCard } from '../components/ExpandableCard'
import { Icon, type IconName } from '../components/Icons'
import { Link, navigate } from '../router'

const REFRESH_MS = 5000
const statuses = ['online', 'offline']

export function Overview() {
  const [data, setData] = useState<OverviewData | null>(null)
  const [error, setError] = useState('')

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
    <div>
      <div className="page-header">
        <h1>Overview</h1>
        {data && <span className="muted">Updated at {formatTime(data.generated_at)} · refreshes every 5s</span>}
      </div>
      <ErrorMessage message={error} />
      {!data ? (
        !error && <p className="muted">Loading…</p>
      ) : (
        <>
          <div className="stats">
            <Stat icon="users" label="Players queued" value={data.queued_players_total} />
            <Stat icon="games" label="Matches created" value={data.matches_created_total} />
            <Stat icon="servers" label="Servers" value={data.servers.total} />
            <Stat icon="pending" label="Servers in cooldown" value={data.servers.in_cooldown}
              tone={data.servers.in_cooldown > 0 ? 'warn' : undefined} />
            <Stat icon="servers" label="Unresponsive servers" value={data.servers.in_unresponsive}
              tone={data.servers.in_unresponsive > 0 ? 'danger' : undefined} />
            <Stat icon="games" label="Games" value={data.games.total}
              note={`${data.games.enabled} enabled · ${data.games.disabled} disabled`} />
          </div>

          <section className="card">
            <h2>Servers by status</h2>
            <div className="actions">
              {statuses.map((status) => (
                <div key={status} className="actions">
                  <StatusBadge status={status} />
                  <strong>{data.servers.by_status?.[status] ?? 0}</strong>
                </div>
              ))}
            </div>
          </section>

          <section className="section">
            <h2>Queues by game / mode / region</h2>
            <CardList empty={data.queues.length === 0} emptyText="No players are waiting">
              {data.queues.map((q) => (
                <ExpandableCard
                  key={`${q.game_id}|${q.mode}|${q.region}`}
                  name={`${q.game_id} ${q.mode} ${q.region}`}
                  title={q.game_id}
                  subtitle={`${q.mode} · ${q.region}`}
                  facts={[['Players queued', q.queued_players]]}
                >
                  <Details items={[
                    ['Game', <Link to={`/games/${encodeURIComponent(q.game_id)}`}>{q.game_id}</Link>],
                    ['Mode', q.mode],
                    ['Region', q.region],
                    ['Players queued', q.queued_players],
                    ['Longest wait (seconds)', q.oldest_wait_sec],
                  ]} />
                </ExpandableCard>
              ))}
            </CardList>
          </section>

          <section className="section">
            <h2>Servers in cooldown</h2>
            <CardList empty={data.cooldown_servers.length === 0} emptyText="No servers in cooldown">
              {data.cooldown_servers.map((s) => (
                <ExpandableCard key={s.server_id} name={s.server_id} tone="warn" title={<span className="mono">{s.server_id}</span>}
                  facts={[['Game', s.game_id], ['Cooldown until', formatTime(s.cooldown_until)]]}>
                  <Details items={[
                    ['Server ID', s.server_id],
                    ['Game', s.game_id],
                    ['Cooldown until', formatTime(s.cooldown_until)],
                  ]} />
                </ExpandableCard>
              ))}
            </CardList>
          </section>

          <section className="section">
            <div className="section-header">
              <h2>Unresponsive servers</h2>
              {data.servers.in_unresponsive > 0 && (
                <Link to="/servers?unresponsive=true" className="btn">
                  View all on Game Servers
                </Link>
              )}
            </div>
            <CardList empty={data.unresponsive_servers.length === 0} emptyText="No unresponsive servers">
              {data.unresponsive_servers.map((s) => (
                <ExpandableCard key={s.server_id} name={s.server_id} tone="danger" title={<span className="mono">{s.server_id}</span>}
                  badges={<StatusBadge status={s.is_online ? 'online' : 'offline'} />}
                  facts={[['Game', s.game_id], ['Unresponsive for', formatDurationSince(s.unresponsive_since)]]}
                  actions={
                    <button type="button" className="btn btn-small btn-primary"
                      onClick={() => navigate(`/servers?unresponsive=true&server_id=${encodeURIComponent(s.server_id)}`)}>
                      Manage
                    </button>
                  }>
                  <Details items={[
                    ['Server ID', s.server_id],
                    ['Game', s.game_id],
                    ['Status', <StatusBadge status={s.is_online ? 'online' : 'offline'} />],
                    ['Unresponsive for', formatDurationSince(s.unresponsive_since)],
                    ['Unresponsive since', formatTime(s.unresponsive_since)],
                  ]} />
                </ExpandableCard>
              ))}
            </CardList>
          </section>
        </>
      )}
    </div>
  )
}

function Stat({ icon, label, value, note, tone }: {
  icon: IconName
  label: string
  value: number
  note?: string
  tone?: 'warn' | 'danger'
}) {
  return (
    <div className={tone ? `stat stat-${tone}` : 'stat'}>
      <span className="stat-label"><Icon name={icon} size={16} />{label}</span>
      <span className="stat-value">{value}</span>
      {note && <span className="muted small">{note}</span>}
    </div>
  )
}
