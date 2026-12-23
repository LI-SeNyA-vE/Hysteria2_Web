import { apiFetch } from './client'
import type { Server, DashboardStats, HysteriaConfig } from '@/types'

export const getServers = () => apiFetch<Server[]>('/servers')
export const getStats = () => apiFetch<DashboardStats>('/stats')
export const deleteServer = (id: number) =>
  apiFetch<void>(`/servers/${id}`, { method: 'DELETE' })
export const getServerLogs = (id: number) =>
  apiFetch<{ lines: string[] }>(`/servers/${id}/logs`)
export const getNodeConfig = (id: number) =>
  apiFetch<HysteriaConfig>(`/servers/${id}/config`)
export const saveNodeConfig = (id: number, data: Omit<HysteriaConfig, 'certSha256'>) =>
  apiFetch<void>(`/servers/${id}/config`, { method: 'PUT', body: JSON.stringify(data) })
export const pushNodeUpdate = () =>
  apiFetch<{ version: string; message: string }>('/update/push-nodes', { method: 'POST' })
export const updateServerName = (id: number, displayName: string) =>
  apiFetch<void>(`/servers/${id}`, { method: 'PATCH', body: JSON.stringify({ displayName }) })
