import { test } from 'node:test'
import assert from 'node:assert/strict'
import { capacity } from '../src/components/monitoringState.ts'

test('capacity preserves zero and marks missing values', () => {
  assert.equal(capacity(), '—')
  assert.equal(capacity(12), '12/—')
  assert.equal(capacity(0, 0), '0/0')
  assert.equal(capacity(12, 50), '12/50')
})
