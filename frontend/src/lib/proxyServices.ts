import type { Protocol, ProxyServices } from '@/api/proxies'
import type { Server } from '@/types'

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

function telegramReading(data: ProxyServices): { value: Reading, complete: boolean } {
  const dcs = data.telegramDCs
  if (!Array.isArray(dcs) || dcs.length !== 5 || Array.from(dcs).some(ms => measured(ms) === undefined)) {
    // Keep a legacy reading without treating it as a complete route check.
    return { value: measured(data.telegram), complete: false }
  }
  if (dcs.every(ms => ms === 0)) return { value: 0, complete: true }
  if (dcs.includes(0)) return { value: 'partial', complete: true }
  // Use the middle response time without reordering the cached API data.
  return { value: [...dcs].sort((a, b) => a - b)[2], complete: true }
}

export function serviceReadings(kind: Protocol | 'vpn', data?: ProxyServices, now = Date.now()) {
  if (!data) return
  const age = now - Date.parse(data.checkedAt)
  if (!Number.isFinite(age) || age < -15000 || age > 180000) return

  const telegram = telegramReading(data)
  const russian: Row[] = []
  const summary: Row[] = [['Telegram', telegram.value]]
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
  return { checkedAt: data.checkedAt, summary, russian, telegramComplete: telegram.complete, telegramOnly: kind === 'mtproto' }
}

export type ServiceReadings = ReturnType<typeof serviceReadings>

export type RouteReport = {
  state: 'working' | 'unanswered' | 'unknown' | 'connecting' | 'failed'
  checks?: ServiceReadings
}

export function routeReadings(
  entry: Server | undefined, exit: Server | undefined,
  path: { entryId: number, routeId: number, exitId: number }, now = Date.now(),
): RouteReport | undefined {
  if (!entry || entry.id !== path.entryId || !entry.hy2Running || entry.connectionStatus !== 'online') return
  if (path.routeId !== 0 && !entry.supportsRoutes) return
  if (path.exitId !== 0 && (!exit?.exitReady || exit.id !== path.exitId || !exit.hy2Running || exit.connectionStatus !== 'online')) return
  const check = entry.routeChecks?.find(c => c.routeId === path.routeId && c.exitId === path.exitId)
  if (check?.tunnelState) {
    if (!path.exitId || (check.tunnelState !== 'connecting' && check.tunnelState !== 'failed')) return
    return { state: check.tunnelState }
  }
  const checks = serviceReadings('vpn', check?.services, now)
  if (!checks) return
  // One response proves the path worked, even if a grouped check was incomplete.
  const answered = [...checks.summary, ...checks.russian].some(([, value]) =>
    value === 'partial' || (typeof value === 'number' && value > 0))
  return { checks, state: answered ? 'working' : serviceAvailability(checks) === 'none' ? 'unanswered' : 'unknown' }
}

// A partially responding group (RU or Telegram) is never an all-clear.
export function serviceAvailability(checks: ServiceReadings) {
  if (!checks?.telegramComplete || checks.summary.some(([, value]) => value === undefined)) return
  if (checks.summary.every(([, value]) => value === 0)) return 'none'
  return checks.summary.some(([, value]) => value === 0 || value === 'partial') ? 'partial' : 'all'
}
