import type { GameServer } from '../api/types'

export function capacity(current?: number, max?: number) {
  return current == null ? '—' : `${current}/${max ?? '—'}`
}

// The server list may include a health check from registration or server management.
export function initialMonitoringRows(rows: GameServer[]): GameServer[] {
  return rows.map(row => ({ ...row, last_health: null }))
}

export function monitoringStats(rows: GameServer[]) {
  if (!rows.some(row => row.last_health)) {
    return [['Servers shown', rows.length], ['Reachable', '—'], ['Unreachable', '—'],
      ['Players', '—'], ['Active matches', '—']] as const
  }
  const online = rows.filter(r => r.last_health?.ok)
  return [
    ['Servers shown', rows.length],
    ['Reachable', online.length],
    ['Unreachable', rows.filter(r => r.last_health?.ok === false).length],
    ['Players', online.reduce((n, r) => n + (r.last_health?.metrics?.player_count ?? 0), 0)],
    ['Active matches', online.reduce((n, r) => n + (r.last_health?.metrics?.active_matches ?? 0), 0)],
  ] as const
}
