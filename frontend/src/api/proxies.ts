import { apiFetch } from './client'

export type Protocol = 'mtproto' | 'socks5' | 'http' | 'https'
export interface ProxyInfo {
  id: number
  name: string
  routeId: number
  exitId: number
  serverId: number
  host: string
  kind: Protocol
  port: number
  state: string
  autoFirewall: boolean
  firewall?: string
  checked?: string
  reachable: boolean
  enabled: boolean
  alternative?: number
  expires?: string
  used: number
  limit: number
}
export const getProxies = () => apiFetch<ProxyInfo[]>('/proxies')
export const getAccess = (id: number) =>
  apiFetch<ProxyInfo & { login: string, secret: string }>(`/proxies/${id}/access`, { cache: 'no-store' })
export const createProxy = (data: Pick<ProxyInfo, 'name' | 'serverId' | 'kind' | 'routeId' | 'exitId' | 'port'> & { autoFirewall?: boolean, days: number, limitGB: number }) =>
  apiFetch<{ id: number }>('/proxies', { method: 'POST', body: JSON.stringify(data) })
export const updateProxy = ({ id, change }: { id: number, change?: { enabled: boolean } | { port: number, groupSize?: number, autoFirewall?: boolean } | { autoFirewall: boolean, groupSize?: number } }) =>
  apiFetch<void>(`/proxies/${id}`, { method: change ? 'PATCH' : 'DELETE', body: JSON.stringify(change) })
