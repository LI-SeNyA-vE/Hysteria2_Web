import { apiFetch } from './client'
import type { HysteriaStatus } from '@/types'

export const getHysteriaStatus = () => apiFetch<HysteriaStatus>('/hysteria/status')

export const installHysteria = () =>
  apiFetch<void>('/hysteria/install', { method: 'POST' })

export const startHysteria = () =>
  apiFetch<void>('/hysteria/start', { method: 'POST' })

export const stopHysteria = () =>
  apiFetch<void>('/hysteria/stop', { method: 'POST' })

export const reloadConfig = () =>
  apiFetch<void>('/hysteria/reload-config', { method: 'POST' })

export const regenerateCert = () =>
  apiFetch<{ sha256: string }>('/hysteria/cert/regenerate', { method: 'POST' })
