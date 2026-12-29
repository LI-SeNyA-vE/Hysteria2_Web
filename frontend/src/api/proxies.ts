import { apiFetch } from './client'

export type Protocol = 'mtproto' | 'socks5' | 'http' | 'https'
export const protocols: Record<Protocol, string> = { mtproto: 'Telegram · MTProto', socks5: 'SOCKS5', http: 'HTTP', https: 'HTTPS' }
export interface ProxyPort {
  serverId: number
  kind: Protocol
  port: number
  autoFirewall: boolean
}
export const getProxyPorts = () => apiFetch<ProxyPort[]>('/proxy-ports')
export const saveProxyPort = ({serverId, ...settings}: ProxyPort & {previousPort: number, groupSize: number}) =>
  apiFetch<void>(`/servers/${serverId}/proxy-ports`, { method: 'PUT', body: JSON.stringify(settings) })
export type WebTarget = 'youtube' | 'chatgpt' | 'gemini' | 'github' | 'lenta' | 'rambler'
export type WebIssue = 'denied' | 'region' | 'challenge' | 'redirect' | 'rate_limit' | 'unexpected'
export interface ProxyServices {
  checkedAt: string
  exitCountry?: string
  webIssues?: Partial<Record<WebTarget, WebIssue>>
  telegram: number
  telegramDCs?: number[]
  lenta?: number
  rambler?: number
  youtube?: number
  chatgpt?: number
  gemini?: number
  github?: number
}
export interface ProxyInfo {
  id: number
  revision?: number
  name: string
  routeId: number
  exitId: number
  serverId: number
  host: string
  kind: Protocol
  port: number
  state: string
  detail?: string
  services?: ProxyServices
  reported?: string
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
export const createProxy = (data: Pick<ProxyInfo, 'name' | 'serverId' | 'kind' | 'routeId' | 'exitId'> & { days: number, limitGB: number }) =>
  apiFetch<{ id: number }>('/proxies', { method: 'POST', body: JSON.stringify(data) })
export const editProxy = ({id, ...data}: Pick<ProxyInfo, 'id' | 'name' | 'routeId' | 'exitId'> & { revision: number, limitGB: number, expires: string | null }) =>
  apiFetch<void>(`/proxies/${id}`, { method: 'PUT', body: JSON.stringify(data) })
export const updateProxy = ({ id, change }: { id: number, change?: { enabled: boolean } | { port: number, groupSize?: number, autoFirewall?: boolean } | { autoFirewall: boolean, groupSize?: number } }) =>
  apiFetch<void>(`/proxies/${id}`, { method: change ? 'PATCH' : 'DELETE', body: JSON.stringify(change) })
