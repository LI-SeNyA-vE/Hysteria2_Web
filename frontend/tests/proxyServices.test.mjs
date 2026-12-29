import test from 'node:test'
import assert from 'node:assert/strict'
import { serviceReadings } from '../src/lib/proxyServices.ts'

const now = Date.parse('2026-12-29T15:00:00Z')
const sample = {
  checkedAt: new Date(now).toISOString(), lenta: 19, rambler: 40, telegram: 60,
  telegramDCs: [43, 60, 0, 83, 106],
  youtube: 0, chatgpt: 94, gemini: 0, github: 23,
}

test('site summary uses the mean while details preserve individual timings and no responses', () => {
  for (const kind of ['http', 'https', 'socks5']) {
    const reading = serviceReadings(kind, sample, now)
    const sites = [['YouTube', 0], ['ChatGPT', 94], ['Gemini', 0], ['GitHub', 23]]
    assert.deepEqual(reading.summary, [['RU', 30], ['TG', { availableDCs: 4 }], ...sites])
    assert.deepEqual(reading.details, [
      ['lenta.ru', 19], ['www.rambler.ru', 40],
      ['Telegram DC1', 43], ['Telegram DC2', 60], ['Telegram DC3', 0], ['Telegram DC4', 83], ['Telegram DC5', 106],
      ...sites,
    ])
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
    ['RU', undefined], ['TG DC2', 55], ['YouTube', 104],
    ['ChatGPT', undefined], ['Gemini', undefined], ['GitHub', undefined],
  ])
  assert.deepEqual(reading.details.slice(0, 3), [['lenta.ru', undefined], ['www.rambler.ru', undefined], ['Telegram DC2', 55]])
})

test('only valid measured timings show availability', () => {
  const bad = { ...sample, chatgpt: -1, gemini: 3.5, github: 10001 }
  const reading = serviceReadings('https', bad, now)
  assert.deepEqual(reading.summary.slice(-3), [['ChatGPT', undefined], ['Gemini', undefined], ['GitHub', undefined]])
})

test('MTProto never advertises web access, even if a route has shared results', () => {
  const reading = serviceReadings('mtproto', sample, now)
  assert.deepEqual(reading.summary, [['Telegram', { availableDCs: 4 }]])
  assert.deepEqual(reading.details, [['DC1', 43], ['DC2', 60], ['DC3', 0], ['DC4', 83], ['DC5', 106]])
})

test('one DC2 failure does not mask other DCs, no timing is averaged', () => {
  for (const [telegramDCs, availableDCs] of [
    [[1, 0, 90, 12, 10000], 4], [[0, 0, 0, 0, 0], 0], [[10, 11, 12, 13, 14], 5],
  ]) {
    const reading = serviceReadings('mtproto', { ...sample, telegram: telegramDCs[1], telegramDCs }, now)
    assert.deepEqual(reading.summary, [['Telegram', { availableDCs }]])
    assert.deepEqual(reading.details.map(([, ms]) => ms), telegramDCs)
  }
})

test('absent and malformed DC arrays show only the independently reported DC2 value', () => {
  for (const telegramDCs of [undefined, [], [1, 0], [1, 0, 3, 4, 5, 6], [1, 0, null, 4, 5], [1, 0, 3, 4, 10001]]) {
    const reading = serviceReadings('mtproto', { ...sample, telegram: 0, telegramDCs }, now)
    assert.deepEqual(reading.summary, [['Telegram DC2', 0]])
    assert.deepEqual(reading.details, [['Telegram DC2', 0]])
  }
})

test('expired, missing or invalid reports never produce fresh data', () => {
  assert.equal(serviceReadings('http', sample, now + 180001), undefined)
  assert.equal(serviceReadings('http', sample, now - 60000), undefined)
  assert.equal(serviceReadings('http', { ...sample, checkedAt: 'bad' }, now), undefined)
  assert.equal(serviceReadings('http', undefined, now), undefined)
})
