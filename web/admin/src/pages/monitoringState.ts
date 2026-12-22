import type { GameServer } from '../api/types'

const cooldownMs = 5000

export function pingControls(storage: Pick<Storage, 'getItem' | 'setItem'>, account: string) {
  const key = (id: string) => `monitor:${account}:${id}`
  function remaining(id: string, now: number) {
    const until = Number(storage.getItem(key(id)))
    return Math.max(0, Math.ceil((until - now) / 1000))
  }
  function eligible(rows: GameServer[], busy: Set<string>, now: number) {
    return rows.map(row => row.server_id).filter(id => !busy.has(id) && !remaining(id, now))
  }
  function start(rows: GameServer[], busy: Set<string>, now: number) {
    const ids = eligible(rows, busy, now)
    for (const id of ids) storage.setItem(key(id), String(now + cooldownMs))
    return ids
  }
  return { remaining, eligible, start }
}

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
