import type { Server } from '@/types'
import { exitTraffic, type RouteStatus } from './network.ts'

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
