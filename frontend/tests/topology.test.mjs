import assert from 'node:assert/strict'
import test from 'node:test'
import { routeStatus } from '../src/lib/network.ts'
import { nodeStatus, mainRTT } from '../src/lib/topology.ts'
import { createPanel } from '../demo/panel.mjs'

function network() {
  const panel = createPanel('http://127.0.0.1:4173')
  const servers = panel.api('GET', '/servers', new URLSearchParams(), {})
  const routes = panel.api('GET', '/vpn-routes', new URLSearchParams(), {})
  const paths = (current = true) => routes.map(route => routeStatus(route, servers, current))
  return { servers, routes, paths }
}

test('the scheme distinguishes active routes, measured zeros and missing data', () => {
  const { servers: [main, entry, exit], paths } = network()
  const status = node => nodeStatus(node, true, paths()).text
  assert.equal(status(main), 'Есть трафик')
  assert.equal(status(entry), 'Нет трафика')
  assert.equal(status(exit), 'Есть трафик')
  assert.equal(mainRTT(main, true), undefined)
  assert.ok(mainRTT(entry, true) > 0 && mainRTT(exit, true) > 0)
  assert.equal(nodeStatus(entry, false, paths()).text, 'Нет данных')
  assert.equal(mainRTT(entry, false), undefined)
  assert.equal(paths(false)[0].traffic, undefined)
  main.routeTraffic.routes.pop()
  assert.equal(status(exit), 'Нет замера')
  assert.equal(status(main), 'Есть трафик')
  delete entry.routeTraffic
  assert.equal(status(entry), 'Нет замера')
  entry.hy2Running = false
  assert.equal(status(entry), 'VPN остановлен')
  entry.connectionStatus = 'offline'
  assert.equal(status(entry), 'Нет связи')
  assert.equal(mainRTT(entry, true), undefined)
  entry.connectionStatus = 'delayed'
  assert.equal(nodeStatus(entry, true, paths()).tone, 'text-warning')
})

test('RTT must be a positive, bounded measurement supplied by the agent', () => {
  const { servers: [, entry] } = network()
  for (const ms of [undefined, 0, -4, NaN, 1.75, '30', 15001]) {
    entry.mainRttMs = ms
    assert.equal(mainRTT(entry, true), undefined)
  }
})

test('traffic is scoped to the current path, independent of service availability', () => {
  const { servers: [main,, exit], paths } = network()
  const check = main.routeChecks.find(c => c.routeId === 2)
  const sample = main.routeTraffic
  const path = () => paths().find(p => p.route.id === 2)
  check.services = undefined
  assert.equal(path().state, 'unknown')
  assert.ok(path().traffic.bytes > 0)
  check.tunnelState = 'failed'
  assert.equal(path().traffic, undefined)
  delete check.tunnelState
  exit.connectionStatus = 'delayed'
  assert.equal(path().traffic, undefined)
  exit.connectionStatus = 'online'
  const row = sample.routes.find(r => r.routeId === 2)
  row.exitId = 0
  assert.equal(path().traffic, undefined)
  row.exitId = 3
  row.bytes = -1
  assert.equal(path().traffic, undefined)
  row.bytes = 0
  assert.equal(path().traffic.bytes, 0)
  for (const checkedAt of ['invalid', new Date(Date.now() - 26000).toISOString(), new Date(Date.now() + 30000).toISOString()]) {
    sample.checkedAt = checkedAt
    assert.equal(path().traffic, undefined)
  }
})
