import type { VPNRoute } from '@/api/routes'
import type { Server } from '@/types'
import type { ProxyInfo } from '@/api/proxies'
import { routeReadings, serviceAvailability } from './proxyServices.ts'

export const roles = { main: 'Панель', main_node1: 'Панель и вход', node1: 'Вход', node2: 'Выход' }
export const isMain = (s: Server) => s.role === 'main' || s.role === 'main_node1'
export const isEntry = (s: Server) => s.role === 'node1' || s.role === 'main_node1'
export const serverTitle = (s: Server) => s.displayName || (s.name === 'main' ? 'Main' : s.name)
export const serverLink = (id: number, tab?: string) => '/servers?server=' + id + (tab ? '&tab=' + tab : '')

function freshTraffic(checkedAt: string, bytes: number) {
  const age = Date.now() - Date.parse(checkedAt)
  return age >= -15000 && age < 25000 && Number.isSafeInteger(bytes) && bytes >= 0
}

export function exitTraffic(node: Server, current: boolean) {
  const sample = node.exitTraffic
  if (current && node.role === 'node2' && node.connectionStatus === 'online' && node.hy2Running &&
    sample && freshTraffic(sample.checkedAt, sample.bytes)) return sample
}

function routeTraffic(route: VPNRoute, entry?: Server, exit?: Server) {
  if (entry?.connectionStatus !== 'online' || !entry.hy2Running ||
      (route.exitId && (exit?.connectionStatus !== 'online' || !exit.hy2Running))) return
  const sample = entry.routeTraffic
  if (!sample) return
  const row = sample.routes.find(r => r.routeId === route.id && r.exitId === route.exitId)
  if (!row || !freshTraffic(sample.checkedAt, row.bytes)) return
  const lastActiveAt = row.bytes === 0 && row.lastActiveAt && Date.parse(row.lastActiveAt) < Date.parse(sample.checkedAt)
    ? row.lastActiveAt : undefined
  return { bytes: row.bytes, checkedAt: sample.checkedAt, intervalMs: sample.intervalMs, lastActiveAt }
}

export function routeStatus(route: VPNRoute, servers: Server[], current: boolean) {
  const entry = servers.find(s => s.id === route.entryId && isEntry(s))
  const exit = servers.find(s => s.id === route.exitId && s.role === 'node2')
  const unavailable = !entry?.supportsRoutes || (!!route.exitId && !exit?.exitReady)
  const stopped = [entry, exit].find(s => s?.connectionStatus === 'online' && !s.hy2Running)
  const report = current && !unavailable ? routeReadings(entry, exit, { ...route, routeId: route.id }) : undefined
  const state: keyof typeof routeLabels = !current ? 'unknown' : unavailable ? 'unavailable' : stopped ? 'stopped' : report?.state ?? 'unknown'
  const checks = report?.checks
  const partial = serviceAvailability(checks) === 'partial'
  const traffic = current && !unavailable && state !== 'failed' && state !== 'connecting'
    ? routeTraffic(route, entry, exit) : undefined
  return { route, entry, exit, state, checks, partial, stopped, traffic }
}

export type RouteStatus = ReturnType<typeof routeStatus>
export const routeLabels = {
  working: 'Работает', failed: 'Туннель прерван', stopped: 'VPN остановлен', unavailable: 'Путь недоступен',
  connecting: 'Подключение', unanswered: 'Нет ответов', unknown: 'Нет данных',
}
export function routeTone(state: RouteStatus['state']) {
  switch (state) {
    case 'working': return 'success'
    case 'failed': case 'unavailable': case 'stopped': return 'danger'
    case 'connecting': case 'unanswered': return 'warning'
    default: return 'muted'
  }
}

export function proxyIssue(p: ProxyInfo) {
  if (!p.enabled) return
  const problems: Record<string, string> = {
    busy: 'Порт TCP ' + p.port + ' занят', offline: 'Нет связи с сервером', error: 'Ошибка запуска прокси',
    address: 'Проверьте адрес и TLS', linux: 'Для прокси нужен Linux', route: 'Прокси ожидает каскад',
    expired: 'Срок доступа истёк', limit: 'Трафик исчерпан',
  }
  if (p.state !== 'running') return problems[p.state]
  const age = p.checked ? Date.now() - Date.parse(p.checked) : NaN
  if (age >= -15000 && age < 150000 && !p.reachable) return 'Порт TCP ' + p.port + ' недоступен'
  if (['error', 'ambiguous'].includes(p.firewall ?? '')) return 'Проверьте фаервол'
  if (p.kind === 'mtproto' && ['rejected','incomplete','dial_failed','silent'].includes(p.detail ?? '')) return 'Ошибка подключения Telegram'
}
