import { apiFetch } from './client'

export const issueNodeInvite = (options: { role: 'node1' | 'node2', installed: boolean }) =>
  apiFetch<{ token: string }>('/servers/invites', { method: 'POST', body: JSON.stringify(options) })
