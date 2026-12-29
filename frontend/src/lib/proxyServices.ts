import type { Protocol, ProxyServices } from '@/api/proxies'
import type { Server } from '@/types'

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
    return { summary: [label + ' DC2', dc2], details: [['DC2', dc2]] }
  }
  return {
    summary: [label, { availableDCs: dcs.filter(ms => ms > 0).length }],
    details: dcs.map((ms, i) => [`DC${i + 1}`, ms]),
  }
}

export function serviceReadings(kind: Protocol | 'vpn', data?: ProxyServices, now = Date.now()) {
  if (!data) return
  const age = now - Date.parse(data.checkedAt)
  if (!Number.isFinite(age) || age < -15000 || age > 180000) return

  const telegram = telegramReadings(data, kind === 'mtproto')
  const russian: Row[] = []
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
    russian.push(['lenta.ru', lenta], ['www.rambler.ru', rambler])
  }
  return { checkedAt: data.checkedAt, summary, russian, dataCenters: telegram.details, telegramOnly: kind === 'mtproto' }
}

export type ServiceReadings = ReturnType<typeof serviceReadings>

export function routeReadings(
  entry: Server | undefined, exit: Server | undefined,
  path: { entryId: number, routeId: number, exitId: number }, now = Date.now(),
) {
  if (!entry || entry.id !== path.entryId || !entry.hy2Running || entry.connectionStatus !== 'online') return
  if (path.routeId !== 0 && !entry.supportsRoutes) return
  if (path.exitId !== 0 && (!exit?.exitReady || exit.id !== path.exitId || !exit.hy2Running || exit.connectionStatus !== 'online')) return
  const check = entry.routeChecks?.find(c => c.routeId === path.routeId && c.exitId === path.exitId)
  return serviceReadings('vpn', check?.services, now)
}

// A partially responding group (RU or Telegram) is never an all-clear.
export function serviceAvailability(checks: ServiceReadings) {
  if (!checks || checks.dataCenters.length !== 5 || checks.summary.some(([, value]) => value === undefined)) return
  const states = checks.summary.map(([, v]) => {
    if (typeof v === 'object') return v.availableDCs === 5 ? 'all' : v.availableDCs === 0 ? 'none' : 'partial'
    return v === 'partial' ? 'partial' : v === 0 ? 'none' : 'all'
  })
  if (states.every(state => state === 'all')) return 'all'
  return states.every(state => state === 'none') ? 'none' : 'partial'
}
