import assert from 'node:assert/strict'
import test from 'node:test'
import { exitTraffic, routeStatus } from '../src/lib/network.ts'
import { formatRate, nodeStatus, mainRTT, sampleVolume, subscriptionTotal } from '../src/lib/topology.ts'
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
  assert.equal(status(entry), 'Есть трафик')
  for (const row of entry.routeTraffic.routes) row.bytes = 0
  assert.equal(status(entry), 'Нет трафика')
  assert.equal(status(exit), 'Есть трафик')
  assert.equal(mainRTT(main, true), undefined)
  assert.ok(mainRTT(entry, true) > 0 && mainRTT(exit, true) > 0)
  assert.equal(nodeStatus(entry, false, paths()).text, 'Нет данных')
  assert.equal(mainRTT(entry, false), undefined)
  assert.equal(paths(false)[0].traffic, undefined)
  main.routeTraffic.routes.pop()
  assert.equal(status(exit), 'Есть трафик')
  delete exit.exitTraffic
  assert.equal(status(exit), 'Нет замера')
  entry.routeTraffic.routes.pop()
  assert.equal(status(entry), 'Нет замера')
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

test('demo reports traffic on both Selectel routes and a separate exit reading', t => {
  const start = 1800000000000
  t.mock.timers.enable({ apis: ['Date'], now: start })
  const panel = createPanel('http://127.0.0.1:4174')
  const readings = () => {
    const [, entry, exit] = panel.api('GET', '/servers', new URLSearchParams(), {})
    assert.deepEqual(entry.routeTraffic.routes.map(r => r.exitId), [0, exit.id])
    assert.equal(entry.routeTraffic.intervalMs, 10000)
    assert.equal(exit.exitTraffic.intervalMs, 10000)
    return [...entry.routeTraffic.routes.map(r => r.bytes), exit.exitTraffic.bytes]
  }
  const first = readings()
  t.mock.timers.tick(10000)
  const next = readings()
  assert.ok(next.every((bytes, i) => bytes > 0 && first[i] > 0 && first[i] !== bytes))
})

test('route and exit rates use their own measured intervals and decimal bit units', () => {
  const { servers: [main,, exit], paths } = network()
  const status = () => paths().find(p => p.entry === main && p.exit === exit)
  const route = main.routeTraffic.routes.find(r => r.exitId === exit.id)
  route.bytes = 360 * 1024
  assert.equal(formatRate(status().traffic), '295 Кбит/с')
  assert.equal(sampleVolume(status().traffic), '360 КиБ за 10 с')
  main.routeTraffic.intervalMs = 7500
  assert.equal(formatRate(status().traffic), '393 Кбит/с')
  assert.equal(sampleVolume(status().traffic), '360 КиБ за 7,5 с')
  exit.exitTraffic = { ...exit.exitTraffic, bytes: 526344, intervalMs: 5119 }
  assert.equal(formatRate(exitTraffic(exit, true)), '823 Кбит/с')
  assert.equal(formatRate(exitTraffic(exit, false)), '—')
  assert.equal(formatRate(paths(false)[0].traffic), '—')
})

test('bit rates preserve idle, very small transfers and unit boundaries', () => {
  const rate = (bytes, intervalMs = 10000) => formatRate({ bytes, intervalMs })
  assert.equal(rate(0), '0 бит/с')
  assert.equal(rate(1), '<1 бит/с')
  assert.equal(rate(250), '200 бит/с')
  assert.equal(rate(1250), '1 Кбит/с')
  assert.equal(rate(1249999), '1 Мбит/с')
  assert.equal(rate(1500000), '1,2 Мбит/с')
  assert.equal(rate(1250000000), '1 Гбит/с')
  assert.equal(rate(1250000, 5000), '2 Мбит/с')
  assert.equal(rate(1875000, 15000), '1 Мбит/с')
})

test('missing and invalid intervals keep the volume without inventing a speed', () => {
  const { servers: [main,, exit], paths } = network()
  for (const ms of [undefined, null, 0, -1, 4999, 15001, NaN, 5000.5, '10000']) {
    main.routeTraffic.intervalMs = exit.exitTraffic.intervalMs = ms
    for (const sample of [paths()[0].traffic, exitTraffic(exit, true)]) {
      assert.equal(formatRate(sample), '—')
      assert.match(sampleVolume(sample), /[КМ]иБ · Длительность неизвестна/)
    }
  }
})

test('the exit measures all relay traffic independently of subscription totals', () => {
  const { servers: [main, entry, exit], paths } = network()
  const incoming = () => paths().filter(p => p.route.exitId === exit.id)
  const status = () => nodeStatus(exit, true, paths()).text
  const row = node => node.routeTraffic.routes.find(r => r.exitId === exit.id)
  row(main).bytes = 120
  row(entry).bytes = 15
  exit.exitTraffic.bytes = 340
  assert.equal(subscriptionTotal(incoming()), 135)
  assert.equal(exitTraffic(exit, true).bytes, 340)
  exit.exitTraffic.bytes = 0
  assert.equal(status(), 'Нет трафика')
  assert.equal(exitTraffic(exit, true).bytes, 0)
  row(main).bytes = row(entry).bytes = 0
  assert.equal(subscriptionTotal(incoming()), 0)
  exit.exitTraffic.bytes = 62
  assert.equal(status(), 'Есть трафик')
  row(main).bytes = Number.MAX_SAFE_INTEGER
  row(entry).bytes = 1
  assert.equal(subscriptionTotal(incoming()), undefined)
  delete entry.routeTraffic
  assert.equal(subscriptionTotal(incoming()), undefined)
  assert.equal(subscriptionTotal([]), undefined)
  assert.equal(exitTraffic(exit, true).bytes, 62)
})

test('unknown, stale or invalid exit counters never turn into idle traffic', () => {
  const { servers: [, , exit] } = network()
  const sample = exit.exitTraffic
  assert.equal(exitTraffic(exit, false), undefined)
  for (const change of [{ role: 'node1' }, { connectionStatus: 'delayed' }, { connectionStatus: 'offline' },
    { hy2Running: false }, { exitTraffic: undefined }]) {
    assert.equal(exitTraffic({ ...exit, ...change }, true), undefined)
  }
  for (const bytes of [null, -1, 0.1, NaN, 2 ** 53, '25']) {
    exit.exitTraffic = { ...sample, bytes }
    assert.equal(exitTraffic(exit, true), undefined)
  }
  for (const checkedAt of ['invalid', new Date(Date.now() - 26000).toISOString(), new Date(Date.now() + 30000).toISOString()]) {
    exit.exitTraffic = { ...sample, checkedAt }
    assert.equal(exitTraffic(exit, true), undefined)
  }
})

test('only an idle route can show its last measured activity, never a future timestamp', () => {
  const { servers: [, entry], paths } = network()
  const sample = entry.routeTraffic
  const row = sample.routes[0]
  const read = () => paths().find(p => p.route.id === row.routeId).traffic
  row.lastActiveAt = new Date(Date.parse(sample.checkedAt) - 60000).toISOString()
  assert.equal(read().lastActiveAt, undefined)
  row.bytes = 0
  assert.equal(read().lastActiveAt, row.lastActiveAt)
  for (const at of ['invalid', new Date(Date.now() + 30000).toISOString(), sample.checkedAt]) {
    row.lastActiveAt = at
    assert.equal(read().lastActiveAt, undefined)
  }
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
