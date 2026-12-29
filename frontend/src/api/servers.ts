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

export interface ServerACMEStatus {
  domain: string
  state: 'idle' | 'issuing' | 'active' | 'error'
  error?: string
  managedTls: boolean
  certSource: 'external' | 'selfSigned' | 'panel'
  certIssuer?: string
  certExpiry?: string
}

export const getServerACME = (id: number) => apiFetch<ServerACMEStatus>(`/servers/${id}/tls/acme`)
export const issueServerACME = (id: number, domain: string) =>
  apiFetch<ServerACMEStatus>(`/servers/${id}/tls/acme`, { method: 'POST', body: JSON.stringify({ domain }) })

export const saveRoute = (id: number, target: string) =>
  apiFetch<void>(`/servers/${id}/route`, { method: 'PUT', body: JSON.stringify({ target }) })

export interface CertificateDNS {
  expected: string[]
  actual: string[]
  ok: boolean
  message: string
}

export const getCertificateDNS = (id: number | 'nodes', domain = '') => {
  const path = id === 'nodes' ? '/domains/nodes/dns' : `/servers/${id}/tls/dns`
  return apiFetch<CertificateDNS>(`${path}?domain=${encodeURIComponent(domain)}`)
}

export interface DomainSettings {
  mainId: number
  main?: ServerACMEStatus
  domain: string
  suggested: string
  zone: string
}
export const getDomains = () => apiFetch<DomainSettings>('/domains')
export const enableNodeTLS = (domain: string) =>
  apiFetch<DomainSettings>('/domains/nodes', { method: 'POST', body: JSON.stringify({ domain }) })
