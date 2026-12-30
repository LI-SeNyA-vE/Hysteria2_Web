import type { ProxyServices } from '@/api/proxies'

export type ServerRole = 'main' | 'node1' | 'node2' | 'main_node1'

export interface Server {
  mainRttMs?: number
  exitTraffic?: { checkedAt: string, intervalMs?: number, bytes: number }
  routeTraffic?: {
    checkedAt: string
    intervalMs?: number
    routes: { routeId: number, exitId: number, bytes: number, lastActiveAt?: string }[]
  }
  routeChecks?: {
    routeId: number
    exitId: number
    services?: ProxyServices
    tunnelState?: 'connecting' | 'failed'
  }[]
  sharedProxies?: boolean
  proxyEdits?: boolean
  supportsProxies?: boolean
  connectionStatus: 'online' | 'delayed' | 'offline'
  cascadeTarget: string
  exitReady: boolean
  supportsRoutes: boolean
  supportsProfiles?: boolean
  id: number
  role: ServerRole
  name: string
  displayName: string
  publicIp: string
  panelUrl: string
  hy2Port: number
  hy2Version: string
  hy2Running: boolean
  panelVersion: string
  createdAt: string
  lastSeenAt: string | null
}

export interface User {
  id: number
  name: string
  uuid: string
  password: string
  trafficLimitGb: number
  trafficUsedGb: number
  expireAt: string | null
  isActive: boolean
  serverId: number
  createdAt: string
}

export interface Subscription {
  id: number
  userId: number
  userName: string
  token: string
  url: string
  name: string
  lastAccessedAt: string | null
  createdAt: string
}

export interface CascadeLink {
  id: number
  node1Id: number
  node1Ip: string
  node2Id: number
  node2Ip: string
  node2Password: string
  isActive: boolean
}

export interface HysteriaStatus {
  installed: boolean
  running: boolean
  version: string
  port: number
}

export interface DashboardStats {
  totalUsers: number
  activeUsers: number
  totalTrafficGb: number
  uptime: string
  hysteria: HysteriaStatus
}

export interface CreateUserRequest {
  name: string
  trafficLimitGb: number
  expireDays: number | null
  serverId: number
}

export interface CreateSubscriptionRequest {
  userId: number
  name: string
}

export interface HysteriaConfig {
  transport?: HysteriaTransport
  port: number
  obfsPassword: string
  masqueradeUrl: string
  certSha256: string
  bandwidthUp: string
  bandwidthDown: string
  sni: string
}


export interface HysteriaQUIC {
  initStreamReceiveWindow?: number
  maxStreamReceiveWindow?: number
  initConnReceiveWindow?: number
  maxConnReceiveWindow?: number
  maxIdleTimeout?: string
  maxIncomingStreams?: number
  disablePathMTUDiscovery?: boolean
  disableStatelessReset?: boolean
}

export interface HysteriaTransport {
  quic?: HysteriaQUIC
  congestion?: { type: 'bbr' | 'reno'; bbrProfile?: 'standard' | 'conservative' | 'aggressive' }
  disableLossCompensation?: boolean
  ignoreClientBandwidth?: boolean
  speedTest?: boolean
  disableUDP?: boolean
  udpIdleTimeout?: string
}
