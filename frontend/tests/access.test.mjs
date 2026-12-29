import test from 'node:test'
import assert from 'node:assert/strict'
import { accessState, expiresSoon, localMinute, accessChanges } from '../src/lib/access.ts'

const now = Date.parse('2026-12-29T11:00:00Z')
const user = { isActive: true, trafficUsedGb: 12, trafficLimitGb: 0, expireAt: null }

test('access is independent of the switch when a quota or deadline is reached', () => {
  assert.equal(accessState(user, now), 'active')
  assert.equal(accessState({ ...user, isActive: false }, now), 'disabled')
  assert.equal(accessState({ ...user, trafficLimitGb: 12 }, now), 'exhausted')
  assert.equal(accessState({ ...user, trafficLimitGb: 11.9 }, now), 'exhausted')
  assert.equal(accessState({ ...user, expireAt: new Date(now).toISOString() }, now), 'expired')
  const near = { ...user, expireAt: new Date(now + 7 * 86400000).toISOString() }
  assert.equal(expiresSoon(near, now), true)
  assert.equal(expiresSoon(near, now - 1), false)
  assert.equal(expiresSoon({ ...near, isActive: false }, now), false)
})

test('save only changed fields, keep seconds on quota edit and send null to remove expiry', () => {
  const account = { ...user, expireAt: '2027-01-03T11:11:47+03:00' }
  assert.deepEqual(accessChanges(account, 0, localMinute(account.expireAt)), {})
  assert.deepEqual(accessChanges(account, 20.5, localMinute(account.expireAt)), { trafficLimitGb: 20.5 })
  assert.deepEqual(accessChanges(account, 0, ''), { expireAt: null })
  assert.deepEqual(accessChanges(user, 0, localMinute(new Date(now).toISOString())), { expireAt: new Date(now).toISOString() })
})
