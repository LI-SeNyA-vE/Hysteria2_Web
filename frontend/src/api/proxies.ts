import { apiFetch } from './client'

export type Protocol = 'mtproto' | 'socks5' | 'http' | 'https'
export interface ProxyInfo {
  id: number
  name: string
  serverId: number
  host: string
  kind: Protocol
  port: number
  state: string
  enabled: boolean
  alternative?: number
  expires?: string
  used: number
  limit: number
}
export const getProxies = () => apiFetch<ProxyInfo[]>('/proxies')
export const getAccess = (id: number) =>
  apiFetch<ProxyInfo & { login: string, secret: string }>(`/proxies/${id}/access`, { cache: 'no-store' })
export const createProxy = (data: Pick<ProxyInfo, 'name' | 'serverId' | 'kind' | 'port'> & { days: number, limitGB: number }) =>
  apiFetch<{ id: number }>('/proxies', { method: 'POST', body: JSON.stringify(data) })
export const updateProxy = ({ id, change }: { id: number, change?: { enabled: boolean } | { port: number } }) =>
  apiFetch<void>(`/proxies/${id}`, { method: change ? 'PATCH' : 'DELETE', body: JSON.stringify(change) })
