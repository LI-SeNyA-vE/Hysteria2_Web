import type { Server } from '@/types'
import { exitTraffic, type RouteStatus } from './network.ts'
import { formatBytes } from './utils.ts'

export type TrafficReading = NonNullable<Server['exitTraffic']> & { lastActiveAt?: string }
const rateUnits = ['бит/с', 'Кбит/с', 'Мбит/с', 'Гбит/с', 'Тбит/с', 'Пбит/с']
const rateNumber = new Intl.NumberFormat('ru', { maximumFractionDigits: 1 })
const secondsNumber = new Intl.NumberFormat('ru', { maximumFractionDigits: 3 })

function intervalSeconds(ms?: number) {
  if (ms !== undefined && Number.isInteger(ms) && ms >= 5000 && ms <= 15000) return ms / 1000
}

// Hysteria already reports the bytes transferred in this interval. Browser
// refreshes and delivery delays do not affect its measured duration.
export function formatRate(sample?: TrafficReading) {
  const seconds = intervalSeconds(sample?.intervalMs)
  if (!sample || !seconds || !Number.isSafeInteger(sample.bytes) || sample.bytes < 0) return '—'
  let rate = sample.bytes * 8 / seconds
  if (rate > 0 && rate < 1) return '<1 бит/с'
  let unit = 0
  while (rate >= 999.5) {
    rate /= 1000
    unit++
  }
  return rateNumber.format(rate < 10 ? rate : Math.round(rate)) + ' ' + rateUnits[unit]
}

export function sampleVolume(sample: TrafficReading) {
  const seconds = intervalSeconds(sample.intervalMs)
  const size = formatBytes(sample.bytes / 2 ** 30)
  return seconds ? size + ' за ' + secondsNumber.format(seconds) + ' с' : size + ' · Длительность неизвестна'
}

export function subscriptionTotal(paths: RouteStatus[]) {
  if (!paths.length) return
  let total = 0
  for (const path of paths) {
    if (!path.traffic) return
    total += path.traffic.bytes
  }
  if (Number.isSafeInteger(total)) return total
}

export function mainRTT(node: Server, current: boolean) {
  const ms = node.mainRttMs
  if (current && node.connectionStatus === 'online' && node.role !== 'main_node1' && node.role !== 'main' &&
    ms !== undefined && Number.isInteger(ms) && ms > 0 && ms <= 15000) return ms
}

export function nodeStatus(node: Server, current: boolean, paths: RouteStatus[]) {
  if (!current) return { text: 'Нет данных', tone: 'text-sub' }
  if (node.connectionStatus === 'offline') return { text: 'Нет связи', tone: 'text-danger' }
  if (node.connectionStatus === 'delayed') return { text: 'Отчёт устарел', tone: 'text-warning' }
  if (!node.hy2Running) return { text: 'VPN остановлен', tone: 'text-danger' }

  // Only the exit itself can report the total across all VPN connections.
  const readings = node.role === 'node2' ? [exitTraffic(node, current)]
    : paths.filter(p => p.entry?.id === node.id).map(p => p.traffic)
  if (readings.some(sample => sample?.bytes)) return { text: 'Есть трафик', tone: 'text-success' }
  if (readings.length && readings.every(sample => sample?.bytes === 0)) return { text: 'Нет трафика', tone: 'text-sub' }
  return { text: 'Нет замера', tone: 'text-sub' }
}
