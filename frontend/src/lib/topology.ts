import type { Server } from '@/types'
import type { RouteStatus } from './network.ts'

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

  // A single positive interval proves activity. To declare an idle node we
  // need explicit zeros from every displayed route passing through it.
  const relevant = paths.filter(p => p.entry?.id === node.id || p.exit?.id === node.id)
  if (relevant.some(p => p.traffic?.bytes)) return { text: 'Есть трафик', tone: 'text-success' }
  if (relevant.length && relevant.every(p => p.traffic?.bytes === 0)) return { text: 'Нет трафика', tone: 'text-sub' }
  return { text: 'Нет замера', tone: 'text-sub' }
}
