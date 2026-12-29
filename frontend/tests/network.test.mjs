import test from 'node:test'
import assert from 'node:assert/strict'
import { proxyIssue, routeStatus, isEntry, isMain } from '../src/lib/network.ts'

function example() {
  const route = { id: 8, entryId: 1, exitId: 3 }
  const check = { routeId: 8, exitId: 3, services: { checkedAt: new Date().toISOString(), telegram: 38, exitCountry: 'RU' } }
  const entry = { id: 1, role: 'main_node1', supportsRoutes: true, connectionStatus: 'online', hy2Running: true, routeChecks: [check] }
  const exit = { id: 3, role: 'node2', exitReady: true, connectionStatus: 'online', hy2Running: true }
  return { entry, exit, check, status: (current = true) => routeStatus(route, [entry, exit], current) }
}

test('Main only counts as an entry when it has a VPN role', () => {
  const { entry } = example()
  assert.ok(isEntry(entry) && isMain(entry))
  entry.role = 'main'
  assert.ok(isMain(entry) && !isEntry(entry))
})

test('overview distinguishes a responding route, country restrictions and a broken tunnel', () => {
  const { status, check } = example()
  assert.equal(status().state, 'working')
  assert.equal(status().checks.restricted, true)
  check.tunnelState = 'failed'
  assert.equal(status().state, 'failed')
  assert.equal(status().checks, undefined)
  assert.equal(status(false).state, 'unknown')
})

test('unreachable agents cannot confirm VPN status, stopped services and unavailable exits are distinct', () => {
  const { status, exit } = example()
  exit.hy2Running = false
  exit.connectionStatus = 'offline'
  assert.equal(status().state, 'unknown')
  exit.connectionStatus = 'online'
  assert.equal(status().state, 'stopped')
  assert.equal(status().stopped.id, exit.id)
  exit.hy2Running = true
  exit.exitReady = false
  assert.equal(status().state, 'unavailable')
  assert.equal(status().checks, undefined)
})

test('proxy notices distinguish port conflicts, stale probes and disabled access', () => {
  const p = { enabled: true, state: 'busy', port: 3128 }
  assert.match(proxyIssue(p), /3128 занят/)
  p.state = 'running'
  p.checked = new Date(Date.now() - 180000).toISOString()
  p.reachable = false
  assert.equal(proxyIssue(p), undefined)
  p.checked = new Date().toISOString()
  assert.match(proxyIssue(p), /3128 недоступен/)
  p.enabled = false
  assert.equal(proxyIssue(p), undefined)
})
