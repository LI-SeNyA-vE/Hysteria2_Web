import test from 'node:test'
import assert from 'node:assert/strict'
import { routeReadings, serviceAvailability, serviceReadings } from '../src/lib/proxyServices.ts'

const now = Date.parse('2026-12-29T15:00:00Z')
const sample = {
  checkedAt: new Date(now).toISOString(), lenta: 19, rambler: 40, telegram: 60,
  telegramDCs: [43, 60, 0, 83, 106],
  youtube: 0, chatgpt: 94, gemini: 0, github: 23,
}

test('site summary uses the mean while details preserve individual timings and no responses', () => {
  for (const kind of ['http', 'https', 'socks5', 'vpn']) {
    const reading = serviceReadings(kind, sample, now)
    const sites = [['YouTube', 0], ['ChatGPT', 94], ['Gemini', 0], ['GitHub', 23]]
    assert.deepEqual(reading.summary, [['RU', 30], ['Telegram', 'partial'], ...sites])
    assert.deepEqual(reading.russian, [['lenta.ru', 19], ['www.rambler.ru', 40]])
  }
})

test('partial, unavailable and unmeasured site pairs stay distinct', () => {
  const ru = (lenta, rambler) => serviceReadings('https', { ...sample, lenta, rambler }, now).summary[0][1]
  assert.equal(ru(0, 31), 'partial')
  assert.equal(ru(17, 0), 'partial')
  assert.equal(ru(0, 0), 0)
  assert.equal(ru(-1, 21), undefined)
  assert.equal(ru(-1, 0), undefined)
  assert.equal(ru(21, undefined), undefined)
  assert.equal(ru(-5, 0), undefined)
})

test('older agents cannot supply timings for new targets', () => {
  const legacy = { checkedAt: sample.checkedAt, yandex: 16, mail: 22, telegram: 55, youtube: 104 }
  const reading = serviceReadings('socks5', legacy, now)
  assert.deepEqual(reading.summary, [
    ['RU', undefined], ['Telegram', 55], ['YouTube', 104],
    ['ChatGPT', undefined], ['Gemini', undefined], ['GitHub', undefined],
  ])
  assert.deepEqual(reading.russian, [['lenta.ru', undefined], ['www.rambler.ru', undefined]])
  assert.equal(serviceAvailability(reading), undefined)
})

test('only valid measured timings show availability', () => {
  const bad = { ...sample, chatgpt: -1, gemini: 3.5, github: 10001 }
  const reading = serviceReadings('https', bad, now)
  assert.deepEqual(reading.summary.slice(-3), [['ChatGPT', undefined], ['Gemini', undefined], ['GitHub', undefined]])
})

test('MTProto never advertises web access, even if a route has shared results', () => {
  const reading = serviceReadings('mtproto', sample, now)
  assert.deepEqual(reading.summary, [['Telegram', 'partial']])
  assert.deepEqual(reading.russian, [])
})

test('Telegram shows one typical latency or an explicit failure, without changing probe order', () => {
  for (const [telegramDCs, expected] of [
    [[230, 11, 220, 10, 328], 220],
    [[9, 10000, 101, 42, 12], 42],
    [[1, 0, 90, 12, 10000], 'partial'],
    [[0, 10, 0, 0, 0], 'partial'],
    [[0, 0, 0, 0, 0], 0],
  ]) {
    const data = { ...sample, telegram: telegramDCs[1], telegramDCs: Object.freeze(telegramDCs) }
    const reading = serviceReadings('mtproto', data, now)
    assert.deepEqual(reading.summary, [['Telegram', expected]])
    assert.equal('dataCenters' in reading, false)
    assert.deepEqual(serviceReadings('vpn', data, now).summary[1], reading.summary[0])
  }
})

test('older or incomplete reports only use the single reported timing', () => {
  for (const telegramDCs of [undefined, [], [1, 0], [1, 0, 3, 4, 5, 6], [1, 0, null, 4, 5], [1, 0, 3, 4, 10001]]) {
    const reading = serviceReadings('mtproto', { ...sample, telegram: 0, telegramDCs }, now)
    assert.deepEqual(reading.summary, [['Telegram', 0]])
    assert.equal(serviceAvailability(reading), undefined)
    assert.equal(serviceReadings('mtproto', { ...sample, telegram: -1, telegramDCs }, now).summary[0][1], undefined)
  }
})

test('expired, missing or invalid reports never produce fresh data', () => {
  assert.equal(serviceReadings('http', sample, now + 180001), undefined)
  assert.equal(serviceReadings('http', sample, now - 60000), undefined)
  assert.equal(serviceReadings('http', { ...sample, checkedAt: 'bad' }, now), undefined)
  assert.equal(serviceReadings('http', undefined, now), undefined)
})

test('a summary distinguishes partial coverage, missing data and complete failure', () => {
  const all = { ...sample, youtube: 47, gemini: 21, telegramDCs: [43, 60, 12, 83, 106] }
  const status = override => serviceAvailability(serviceReadings('vpn', { ...all, ...override }, now))
  assert.equal(status({}), 'all')
  assert.equal(status({ lenta: 0 }), 'partial')
  assert.equal(status({ github: 0 }), 'partial')
  assert.equal(status({ telegramDCs: sample.telegramDCs }), 'partial')
  assert.equal(status({ chatgpt: undefined }), undefined)
  assert.equal(status({ telegramDCs: undefined }), undefined)
  assert.equal(status({ lenta: 0, rambler: 0, youtube: 0, chatgpt: 0, gemini: 0, github: 0, telegramDCs: [0, 0, 0, 0, 0] }), 'none')
})

const path = { entryId: 7, routeId: 8, exitId: 9 }
const exit = { id: 9, exitReady: true, connectionStatus: 'online', hy2Running: true }
const entry = {
  id: 7, connectionStatus: 'online', hy2Running: true, supportsRoutes: true,
  routeChecks: [
    { routeId: 0, exitId: 9, services: { ...sample, youtube: 22 } },
    { routeId: 8, exitId: 9, services: sample },
    { routeId: 12, exitId: 0, services: { ...sample, youtube: 61 } },
  ],
}

test('only the exact entry, route and exit can supply measurements, even on shared paths', () => {
  const youtube = (routeId, exitId) => routeReadings(entry, exitId ? exit : undefined, { ...path, routeId, exitId }, now)?.checks?.summary[2][1]
  assert.equal(youtube(0, 9), 22)
  assert.equal(youtube(8, 9), 0)
  assert.equal(youtube(12, 0), 61)
  assert.equal(youtube(0, 0), undefined)
  assert.equal(youtube(8, 0), undefined)
  assert.equal(youtube(12, 9), undefined)
  assert.equal(routeReadings({ ...entry, id: 10 }, exit, path, now), undefined)
  assert.equal(routeReadings(entry, { ...exit, id: 10 }, path, now), undefined)
})

test('unavailable servers and stale reports cannot supply route results', () => {
  for (const change of [{ connectionStatus: 'offline' }, { connectionStatus: 'delayed' }, { hy2Running: false }]) {
    assert.equal(routeReadings({ ...entry, ...change }, exit, path, now), undefined)
    assert.equal(routeReadings(entry, { ...exit, ...change }, path, now), undefined)
  }
  assert.equal(routeReadings(entry, undefined, path, now), undefined)
  assert.equal(routeReadings(entry, { ...exit, exitReady: false }, path, now), undefined)
  assert.equal(routeReadings({ ...entry, routeChecks: undefined }, exit, path, now), undefined)
  assert.equal(routeReadings(entry, exit, path, now + 180001), undefined)
})

test('a single fresh service response confirms the path, including partial and legacy readings', () => {
  const silent = { ...sample, lenta: 0, rambler: 0, youtube: 0, chatgpt: 0, gemini: 0, github: 0,
    telegram: 0, telegramDCs: [0, 0, 0, 0, 0] }
  for (const routeId of [0, 8]) {
    const state = changes => routeReadings({
      ...entry, routeChecks: [{ routeId, exitId: 9, services: { ...silent, ...changes } }],
    }, exit, { ...path, routeId }, now)?.state
    assert.equal(state({}), 'unanswered')
    assert.equal(state({ github: 1 }), 'working')
    assert.equal(state({ lenta: 21 }), 'working')
    assert.equal(state({ rambler: 30, lenta: undefined }), 'working')
    assert.equal(state({ telegramDCs: [0, 0, 17, 0, 0] }), 'working')
    assert.equal(state({ telegramDCs: undefined, telegram: 12 }), 'working')
    assert.equal(state({ telegramDCs: undefined }), 'unknown')
    assert.equal(state({ github: undefined }), 'unknown')
    assert.equal(state({ chatgpt: -1 }), 'unknown')
    assert.equal(state({ checkedAt: 'bad' }), undefined)
  }
  assert.equal(routeReadings(entry, undefined, { ...path, routeId: 12, exitId: 0 }, now).state, 'working')
})

test('tunnel status supersedes previous results only for the matching active cascade', () => {
  for (const routeId of [0, 8]) {
    const route = { ...path, routeId }
    for (const tunnelState of ['failed', 'connecting']) {
      const report = { routeId, exitId: 9, tunnelState }
      const server = { ...entry, routeChecks: [report] }
      assert.deepEqual(routeReadings(server, exit, route, now), { state: tunnelState })
      assert.deepEqual(routeReadings({ ...entry, routeChecks: [{ ...report, services: sample }] }, exit, route, now), { state: tunnelState })
      assert.equal(routeReadings(server, exit, { ...route, routeId: routeId ? 0 : 8 }, now), undefined)
      assert.equal(routeReadings(server, { ...exit, id: 11 }, { ...route, exitId: 11 }, now), undefined)
      assert.equal(routeReadings({ ...server, connectionStatus: 'offline' }, exit, route, now), undefined)
      assert.equal(routeReadings(server, { ...exit, connectionStatus: 'delayed' }, route, now), undefined)
      assert.equal(routeReadings({ ...entry, routeChecks: [{ ...report, exitId: 0 }] }, undefined, { ...route, exitId: 0 }, now), undefined)
    }
  }
})
