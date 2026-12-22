import { test } from 'node:test'
import assert from 'node:assert/strict'
import { capacity, initialMonitoringRows, monitoringStats, pingControls } from '../src/pages/monitoringState.ts'

function tab() {
  const values = new Map()
  return { getItem: key => values.get(key) ?? null, setItem: (key, value) => values.set(key, value) }
}

test('Ping and Ping All share a per-server timer only in the current tab and account', () => {
  const storage = tab()
  const first = pingControls(storage, 'reader')
  const rows = [{ server_id: 'a' }, { server_id: 'b' }]
  const idle = new Set()
  assert.deepEqual(first.start(rows.slice(0, 1), idle, 1000), ['a'])
  const reload = pingControls(storage, 'reader')
  assert.equal(reload.remaining('a', 3000), 3)
  assert.deepEqual(reload.start(rows, idle, 3000), ['b'])
  assert.deepEqual(reload.start(rows.slice(1), idle, 4000), [])
  assert.deepEqual(reload.eligible(rows, idle, 5999), [])
  assert.deepEqual(reload.eligible(rows, idle, 6000), ['a'])
  assert.deepEqual(reload.eligible(rows, new Set(['a']), 6000), [])
  assert.deepEqual(pingControls(storage, 'another').eligible(rows, idle, 4000), ['a', 'b'])
  assert.deepEqual(pingControls(tab(), 'reader').eligible(rows, idle, 4000), ['a', 'b'])
})

test('totals ignore stale metrics and unknown servers, capacity preserves zero', () => {
  const metrics = { player_count: 85, active_matches: 12 }
  const stats = monitoringStats([
    { last_health: { ok: true, metrics } },
    { last_health: { ok: false, metrics } },
    { last_health: null },
  ])
  assert.deepEqual(stats.map(([, value]) => value), [3, 1, 1, 85, 12])
  assert.equal(capacity(12), '12/—')
  assert.equal(capacity(0, 0), '0/0')
  assert.equal(capacity(12, 50), '12/50')
})

test('opening monitoring ignores previously cached health and resets totals', () => {
  const servers = [{ server_id: 'a', last_health: { ok: true, metrics: { player_count: 12 } } }]
  const rows = initialMonitoringRows(servers)
  assert.equal(rows[0].last_health, null)
  assert.deepEqual(monitoringStats(rows).map(([, value]) => value), [1, '—', '—', '—', '—'])
  assert.equal(servers[0].last_health.ok, true)
})
