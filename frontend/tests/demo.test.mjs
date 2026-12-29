import test from 'node:test'
import assert from 'node:assert/strict'
import { createPanel } from '../demo/panel.mjs'

function session() {
  const panel = createPanel('http://127.0.0.1:4173')
  return {
    api: (method, path, body = {}) => panel.api(method, path, new URLSearchParams(), body),
    profiles: token => Buffer.from(panel.download(token, true), 'base64').toString().split('\n'),
  }
}

test('demo keeps a subscription through quota edits and applies per-user route exclusions', () => {
  const { api, profiles } = session()
  const originalCount = api('GET', '/stats').activeUsers
  const user = api('POST', '/users', { name: 'Тест', serverId: 1, trafficLimitGb: 1, expireDays: 30 })
  const sub = api('POST', '/subscriptions', { name: 'Ноутбук', userId: user.id })
  const before = profiles(sub.token)
  assert.equal(before.length, 4)
  api('PUT', '/users/' + user.id, { trafficLimitGb: 10, expireAt: null })
  assert.deepEqual(profiles(sub.token), before)
  const [route] = api('GET', '/vpn-routes')
  api('PUT', '/vpn-routes', { ...route, excluded: [user.id] })
  assert.deepEqual(profiles(sub.token), before.slice(1))
  assert.equal(api('GET', '/stats').activeUsers, originalCount + 1)
  assert.equal(session().api('GET', '/stats').activeUsers, originalCount)
  api('DELETE', '/users/' + user.id)
  assert.throws(() => profiles(sub.token), { status: 404 })
})

test('demo protects proxy routes and falls back to individual profiles or a single link', () => {
  const { api, profiles } = session()
  const [sub] = api('GET', '/subscriptions')
  const proxies = api('GET', '/proxies')
  const busy = proxies.find(p => p.state === 'busy')
  api('PUT', '/servers/' + busy.serverId + '/proxy-ports', {
    kind: busy.kind, previousPort: busy.port, port: busy.alternative, groupSize: 1, autoFirewall: true,
  })
  assert.equal(api('GET', '/proxies/' + busy.id + '/access').state, 'running')
  const linked = proxies.find(p => p.routeId)
  assert.throws(() => api('DELETE', '/vpn-routes/' + linked.routeId), { status: 409 })
  for (const p of proxies) api('DELETE', '/proxies/' + p.id)
  for (const r of api('GET', '/vpn-routes')) api('DELETE', '/vpn-routes/' + r.id)
  assert.equal(profiles(sub.token).length, 2)
  const [pair] = api('GET', '/profile-pairs')
  api('DELETE', '/profile-pairs/' + pair.id)
  assert.equal(profiles(sub.token).length, 1)
  api('PUT', '/profile-pairs', pair)
  assert.equal(profiles(sub.token).length, 2)
})
