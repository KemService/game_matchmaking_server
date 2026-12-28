import { test } from 'node:test'
import assert from 'node:assert/strict'
import { configChanges } from '../src/components/configChanges.ts'

test('config editor sends changed top-level keys only, including false and null', () => {
  const original = { keep: 1, rules: { old: 1 }, enabled: true }
  const next = { keep: 1, rules: { size: 3 }, enabled: false, limit: null }
  assert.deepEqual(configChanges(original, JSON.stringify(next)), { rules: next.rules, enabled: false, limit: null })
})

test('config editor rejects malformed, unchanged and deleted keys', () => {
  for (const text of ['{', 'null', '[]', '42', '{}', '{"a":1}']) {
    assert.equal(typeof configChanges({ a: 1 }, text), 'string')
  }
})
