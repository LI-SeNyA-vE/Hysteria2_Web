import test from 'node:test'
import assert from 'node:assert/strict'
import { serviceReadings } from '../src/lib/proxyServices.ts'

const now = Date.parse('2026-12-29T15:00:00Z')
const sample = { checkedAt: new Date(now).toISOString(), yandex: 19, mail: 40, telegram: 60, youtube: 0 }

test('site summary uses the mean while details preserve individual timings and no responses', () => {
  for (const kind of ['http', 'https', 'socks5']) {
    const reading = serviceReadings(kind, sample, now)
    assert.deepEqual(reading.summary, [['RU', 30], ['TG', 60], ['YouTube', 0]])
    assert.deepEqual(reading.details.slice(0, 2), [['ya.ru', 19], ['mail.ru', 40]])
  }
})

test('partial, unavailable and unmeasured site pairs stay distinct', () => {
  const ru = (yandex, mail) => serviceReadings('https', { ...sample, yandex, mail }, now).summary[0][1]
  assert.equal(ru(0, 31), 'partial')
  assert.equal(ru(17, 0), 'partial')
  assert.equal(ru(0, 0), 0)
  assert.equal(ru(-1, 21), 'partial')
  assert.equal(ru(-1, 0), 'captcha')
  assert.equal(serviceReadings('http', { ...sample, yandex: -1 }, now).details[0][1], 'captcha')
  assert.equal(ru(21, undefined), undefined)
  assert.equal(ru(-5, 0), undefined)
})

test('MTProto never advertises web access, even if a route has shared results', () => {
  const reading = serviceReadings('mtproto', sample, now)
  assert.deepEqual(reading.summary, [['Только Telegram', 60]])
  assert.deepEqual(reading.details, [['Telegram · MTProto', 60]])
})

test('expired, missing or invalid reports never produce fresh data', () => {
  assert.equal(serviceReadings('http', sample, now + 180001), undefined)
  assert.equal(serviceReadings('http', sample, now - 60000), undefined)
  assert.equal(serviceReadings('http', { ...sample, checkedAt: 'bad' }, now), undefined)
  assert.equal(serviceReadings('http', undefined, now), undefined)
})
