import { apiFetch } from './client'

export type VPNRoute = {
  id: number
  name: string
  autoName: boolean
  entryId: number
  exitId: number
  excluded: number[] | null
}

export const getVPNRoutes = () => apiFetch<VPNRoute[]>('/vpn-routes')
export const resetRouteNames = () => apiFetch<void>('/vpn-routes/auto-names', { method: 'POST' })
export const deleteVPNRoute = (id: number) => apiFetch<void>('/vpn-routes/' + id, { method: 'DELETE' })
export const saveVPNRoute = (route: VPNRoute) =>
  apiFetch<VPNRoute>('/vpn-routes', { method: 'PUT', body: JSON.stringify(route) })
