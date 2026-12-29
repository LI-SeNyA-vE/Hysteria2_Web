import type { Protocol, ProxyServices } from '@/api/proxies'

// Zero means the service check failed. Missing measurements stay unknown.
export type Reading = number | 'partial' | { availableDCs: number } | undefined
type Row = [name: string, value: Reading]

function measured(ms?: number) {
  return ms !== undefined && Number.isInteger(ms) && ms >= 0 && ms <= 10000 ? ms : undefined
}

function russianSites(lenta?: number, rambler?: number): Reading {
  if (lenta === undefined || rambler === undefined) return
  if ((lenta === 0) !== (rambler === 0)) return 'partial'
  return Math.round((lenta + rambler) / 2)
}

function telegramReadings(data: ProxyServices, telegramOnly: boolean): { summary: Row, details: Row[] } {
  const dcs = data.telegramDCs
  const label = telegramOnly ? 'Telegram' : 'TG'
  if (!Array.isArray(dcs) || dcs.length !== 5 || Array.from(dcs).some(ms => measured(ms) === undefined)) {
    // Older agents only tested DC2. Never extrapolate this result to other DCs.
    const dc2 = measured(data.telegram)
    return { summary: [label + ' DC2', dc2], details: [['Telegram DC2', dc2]] }
  }
  return {
    summary: [label, { availableDCs: dcs.filter(ms => ms > 0).length }],
    details: dcs.map((ms, i) => [`${telegramOnly ? '' : 'Telegram '}DC${i + 1}`, ms]),
  }
}

export function serviceReadings(kind: Protocol, data?: ProxyServices, now = Date.now()) {
  if (!data) return
  const age = now - Date.parse(data.checkedAt)
  if (!Number.isFinite(age) || age < -15000 || age > 180000) return

  const telegram = telegramReadings(data, kind === 'mtproto')
  const details = telegram.details
  const summary = [telegram.summary]
  if (kind !== 'mtproto') {
    const lenta = measured(data.lenta)
    const rambler = measured(data.rambler)
    const sites: Row[] = [
      ['YouTube', measured(data.youtube)],
      ['ChatGPT', measured(data.chatgpt)],
      ['Gemini', measured(data.gemini)],
      ['GitHub', measured(data.github)],
    ]
    summary.unshift(['RU', russianSites(lenta, rambler)])
    summary.push(...sites)
    details.unshift(['lenta.ru', lenta], ['www.rambler.ru', rambler])
    details.push(...sites)
  }
  return { checkedAt: data.checkedAt, summary, details }
}
