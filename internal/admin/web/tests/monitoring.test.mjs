import { test } from 'node:test'
import assert from 'node:assert/strict'
import { capacity, initialMonitoringRows, monitoringStats } from '../src/components/monitoringState.ts'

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
