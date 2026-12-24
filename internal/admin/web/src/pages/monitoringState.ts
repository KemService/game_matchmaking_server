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
    return [['Máy chủ đang xem', rows.length], ['Kết nối được', '—'], ['Mất kết nối', '—'],
      ['Người chơi', '—'], ['Trận đang chạy', '—']] as const
  }
  const online = rows.filter(r => r.last_health?.ok)
  return [
    ['Máy chủ đang xem', rows.length],
    ['Kết nối được', online.length],
    ['Mất kết nối', rows.filter(r => r.last_health?.ok === false).length],
    ['Người chơi', online.reduce((n, r) => n + (r.last_health?.metrics?.player_count ?? 0), 0)],
    ['Trận đang chạy', online.reduce((n, r) => n + (r.last_health?.metrics?.active_matches ?? 0), 0)],
  ] as const
}
