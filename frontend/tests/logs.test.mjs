import test from 'node:test'
import assert from 'node:assert/strict'
import { parseLog, selectLogs, defaults } from '../src/lib/logs.ts'

const entries = [
  '2026/12/27 23:59:59 HTTP сервер запущен',
  '2026/12/28 00:00:00 http: TLS handshake error from 192.0.2.1',
  '2026/12/28 00:00:00 ошибка запуска',
  '2026-12-28T00:00:59.999Z\t\x1b[33mWARN\x1b[0m\tTCP error\t{"addr":"192.0.2.1"}',
  '2026-12-28T00:01:00Z INFO ready',
  'без времени',
].map(parseLog)
const ids = filters => selectLogs(entries, { ...defaults, ...filters }).map(e => e.index)

test('explicit severity wins over message, search includes fields', () => {
  assert.deepEqual(ids({ level: 'WARN', query: '192.0.2.1' }), [3])
  assert.deepEqual(ids({ level: 'ERROR', query: 'tls' }), [1])
  assert.equal(parseLog('2026-12-28T09:00:00+03:00 WARNING message').level, 'WARN')
})
test('minute boundaries and undated records', () => {
  const minute = '2026-12-28T00:00'
  assert.deepEqual(ids({ from: minute, to: minute }), [3, 2, 1])
  assert.deepEqual(ids({ to: minute }), [3, 2, 1, 0])
  assert.deepEqual(ids({ from: minute }), [4, 3, 2, 1])
  assert.deepEqual(ids({ from: minute, to: '2026-12-27T23:59' }), [])
})
test('deterministic order for identical timestamps and levels', () => {
  assert.deepEqual(ids({}), [4, 3, 2, 1, 0, 5])
  assert.deepEqual(ids({ order: 'old' }), [0, 1, 2, 3, 4, 5])
  assert.deepEqual(ids({ order: 'severity' }), [2, 1, 3, 4, 0, 5])
})
