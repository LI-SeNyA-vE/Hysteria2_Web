import assert from 'node:assert/strict'
import test from 'node:test'
import { regionalSupport } from '../src/lib/serviceRegions.ts'

test('regional availability belongs to the exit and covers separate products', () => {
  for (const [country, chatgpt, gemini, youtubePremium] of [
    ['RU', false, false, false],
    ['NL', true, true, true],
    ['DE', true, true, true],
    ['KZ', true, true, true],
    ['BY', false, false, true],
    ['CN', false, false, false],
    ['HK', false, true, true],
    ['AM', true, true, false],
  ]) {
    assert.deepEqual(regionalSupport(country), { country, chatgpt, gemini, youtubePremium })
  }
})

test('an unknown exit cannot be classified as supported or restricted', () => {
  for (const country of [undefined, null, '', 'XX', 'ZZ', 'T1', 'EU', 'nl', 'RU ', 'Selectel_RU', '192.0.2.1']) {
    assert.equal(regionalSupport(country), undefined)
  }
})
