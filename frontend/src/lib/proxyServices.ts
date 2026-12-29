import type { Protocol, ProxyServices } from '@/api/proxies'

// Zero means the service check failed. Missing measurements stay unknown.
export type Reading = number | 'partial' | undefined
type Row = [name: string, value: Reading]

function measured(ms?: number) {
  return ms !== undefined && Number.isInteger(ms) && ms >= 0 && ms <= 10000 ? ms : undefined
}

function russianSites(lenta?: number, rambler?: number): Reading {
  if (lenta === undefined || rambler === undefined) return
  if ((lenta === 0) !== (rambler === 0)) return 'partial'
  return Math.round((lenta + rambler) / 2)
}

export function serviceReadings(kind: Protocol, data?: ProxyServices, now = Date.now()) {
  if (!data) return
  const age = now - Date.parse(data.checkedAt)
  if (!Number.isFinite(age) || age < -15000 || age > 180000) return

  const telegram = measured(data.telegram)
  const details: Row[] = [['Telegram · MTProto', telegram]]
  const summary: Row[] = []
  if (kind === 'mtproto') {
    summary.push(['Только Telegram', telegram])
  } else {
    const lenta = measured(data.lenta)
    const rambler = measured(data.rambler)
    const sites: Row[] = [
      ['YouTube', measured(data.youtube)],
      ['ChatGPT', measured(data.chatgpt)],
      ['Gemini', measured(data.gemini)],
      ['GitHub', measured(data.github)],
    ]
    summary.push(['RU', russianSites(lenta, rambler)], ['TG', telegram], ...sites)
    details.unshift(['lenta.ru', lenta], ['www.rambler.ru', rambler])
    details.push(...sites)
  }
  return { checkedAt: data.checkedAt, summary, details }
}
